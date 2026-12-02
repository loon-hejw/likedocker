package isolation

import "context"

func WithJobWorkspace(_ context.Context, dir, _ string, run func(string) (bool, error)) error {
	_, err := run(dir)
	return err
}
