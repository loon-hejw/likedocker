package runtime

import "testing"

func TestNewContainerID(t *testing.T) {
	id1, err := newContainerID()
	if err != nil {
		t.Fatalf("newContainerID error: %v", err)
	}
	// 6 random bytes hex-encoded = 12 chars.
	if len(id1) != 12 {
		t.Errorf("id length = %d, want 12 (got %q)", len(id1), id1)
	}

	id2, err := newContainerID()
	if err != nil {
		t.Fatal(err)
	}
	if id1 == id2 {
		t.Error("two generated IDs collided")
	}
}
