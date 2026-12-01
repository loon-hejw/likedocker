package cluster

import (
	"errors"
	"log"
)

type apiError struct {
	code    int
	message string
	unknown bool
}

func (e *apiError) Error() string { return e.message }

func problem(code int, msg string) error { return &apiError{code: code, message: msg} }

func unknownOutcome(msg string) error { return &apiError{code: 502, message: msg, unknown: true} }

func asAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	var problem *taskError
	if errors.As(err, &problem) {
		codes := map[errorKind]int{invalid: 400, missing: 404, unavailable: 409, quota: 429}
		return &apiError{code: codes[problem.kind], message: problem.message}
	}
	log.Printf("sandbox API: %v", err)
	return &apiError{code: 500, message: "control service error"}
}
