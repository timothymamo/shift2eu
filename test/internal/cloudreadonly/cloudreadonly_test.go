package cloudreadonly_test

import (
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/cloudreadonly"
)

// TestAllowedHoldsConfigureToItsWholePath pins the read-only allow list's one
// command that can return a secret: `configure get` is listed as
// `configure get region`, so any longer path, such as
// `configure get region aws_secret_access_key`, is no read (auditor 6, PRD #828).
// The other commands keep their flag-tolerant match: a listed path reads with
// the output and query flags the guide passes.
func TestAllowedHoldsConfigureToItsWholePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want string
		ok   bool
	}{
		{
			name: "the listed configure path reads",
			args: []string{"configure", "get", "region"},
			want: "configure get region",
			ok:   true,
		},
		{
			name: "a configure path one word longer is no read",
			args: []string{"configure", "get", "region", "aws_secret_access_key"},
			want: "",
			ok:   false,
		},
		{
			name: "a configure path two words longer is no read",
			args: []string{"configure", "get", "region", "aws_secret_access_key", "aws_access_key_id"},
			want: "",
			ok:   false,
		},
		{
			name: "a shorter configure path is no read",
			args: []string{"configure", "get"},
			want: "",
			ok:   false,
		},
		{
			name: "a listed command reads with its flags",
			args: []string{"ec2", "describe-volumes", "--output", "json"},
			want: "ec2 describe-volumes",
			ok:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := cloudreadonly.Allowed("aws", tc.args)

			if ok != tc.ok || got != tc.want {
				t.Errorf("Allowed(aws, %q) = (%q, %t), want (%q, %t): `configure get region` is held to its whole path, so no longer path such as `configure get region aws_secret_access_key` reads (auditor 6)",
					tc.args, got, ok, tc.want, tc.ok)
			}
		})
	}
}
