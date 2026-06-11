package image

import "testing"

func TestBuildOverlayOptions(t *testing.T) {
	got := buildOverlayOptions([]string{"/img/top", "/img/base"}, "/c/upper", "/c/work")
	want := "lowerdir=/img/top:/img/base,upperdir=/c/upper,workdir=/c/work"
	if got != want {
		t.Errorf("buildOverlayOptions = %q, want %q", got, want)
	}
}

func TestBuildOverlayOptionsSingle(t *testing.T) {
	got := buildOverlayOptions([]string{"/img/layer"}, "/c/upper", "/c/work")
	want := "lowerdir=/img/layer,upperdir=/c/upper,workdir=/c/work"
	if got != want {
		t.Errorf("buildOverlayOptions single = %q, want %q", got, want)
	}
}
