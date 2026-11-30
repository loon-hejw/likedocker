package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
)

const BaseHeader = "X-Likedocker-Base"

// Only the private host-to-guest vsock server exposes this streaming endpoint.
func (c *Client) projectFiles(ctx context.Context, method, rev string, data io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://sandbox/project-files", data)
	if err != nil {
		return nil, err
	}
	req.Header.Set(BaseHeader, rev)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("guest workspace: %s: %s", resp.Status, b)
	}
	return resp, nil
}
func (c *Client) Export(ctx context.Context, f *os.File) (string, error) {
	resp, err := c.projectFiles(ctx, http.MethodGet, "", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	base := resp.Header.Get(BaseHeader)
	if base != "" && !ValidID(base) {
		return "", errors.New("invalid guest workspace base")
	}
	_, err = io.Copy(f, resp.Body)
	return base, err
}
func (c *Client) Install(ctx context.Context, f *os.File, rev string) error {
	// The caller owns f across uploads and retries.
	resp, err := c.projectFiles(ctx, http.MethodPut, rev, struct{ io.Reader }{f})
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
