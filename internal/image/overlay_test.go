package image

import "testing"

func TestBuildOverlayOptions(t *testing.T) {
	got := buildOverlayOptions("/img/layer", "/c/upper", "/c/work")
	want := "lowerdir=/img/layer,upperdir=/c/upper,workdir=/c/work"
	if got != want {
		t.Errorf("buildOverlayOptions = %q, want %q", got, want)
	}
}
