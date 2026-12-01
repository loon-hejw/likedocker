package session

import "context"

func (m *Manager) platformIsolation(context.Context) (string, error) { return "seatbelt", nil }
func (m *Manager) chooseIsolation(_ context.Context, w *Workload) error {
	w.Isolation = "seatbelt"
	return nil
}
