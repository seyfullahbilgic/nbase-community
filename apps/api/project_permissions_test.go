package main

import (
	"database/sql"
	"errors"
	"testing"
)

func TestProjectGrantFailsClosed(t *testing.T) {
	unavailable := errors.New("database unavailable")
	for _, tc := range []struct {
		name, role, grant, want string
		err                     error
		denied                  bool
	}{
		{"missing", "developer", "", "developer", sql.ErrNoRows, false},
		{"restricted", "developer", "viewer", "viewer", nil, false},
		{"cannot elevate", "viewer", "developer", "viewer", nil, false},
		{"lookup failure", "developer", "", "", unavailable, true},
		{"invalid restriction", "developer", "owner", "", nil, true},
		{"owner bypass", "owner", "viewer", "owner", unavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := applyProjectGrant(tc.role, tc.grant, tc.err)
			if got != tc.want || (err != nil) != tc.denied {
				t.Fatalf("role=%q error=%v", got, err)
			}
		})
	}
}
