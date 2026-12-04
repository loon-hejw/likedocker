// Package tracecontext propagates W3C traceparent over the private runtime
// transports without introducing an exporter or telemetry SDK into the guest.
package tracecontext

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
)

type key struct{}

var valid = regexp.MustCompile("^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$")

func With(ctx context.Context, value string) context.Context {
	if !valid.MatchString(value) || value[:2] == "ff" || value[3:35] == strings.Repeat("0", 32) || value[36:52] == strings.Repeat("0", 16) {
		return ctx
	}
	return context.WithValue(ctx, key{}, value)
}
func Value(ctx context.Context) string { v, _ := ctx.Value(key{}).(string); return v }

type Starter func(context.Context, string) (context.Context, func())

var active atomic.Pointer[Starter]

func Register(s *Starter) { active.Store(s) }
func Start(ctx context.Context, name string) (context.Context, func()) {
	if fn := active.Load(); fn != nil {
		return (*fn)(ctx, name)
	}
	return ctx, func() {}
}

type Transport struct {
	Base http.RoundTripper
	Name string
}

func (t Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, end := Start(r.Context(), t.Name)
	defer end()
	if v := Value(ctx); v != "" {
		r = r.Clone(ctx)
		r.Header.Set("traceparent", v)
	}
	return t.Base.RoundTrip(r)
}
func (t Transport) CloseIdleConnections() {
	if v, ok := t.Base.(interface{ CloseIdleConnections() }); ok {
		v.CloseIdleConnections()
	}
}
func Handler(name string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, end := Start(With(r.Context(), r.Header.Get("traceparent")), name)
		defer end()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
