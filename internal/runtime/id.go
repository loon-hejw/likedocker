package runtime

import "github.com/hejw/likedocker/internal/core/id"

func newContainerID() (string, error) { return id.New() }
