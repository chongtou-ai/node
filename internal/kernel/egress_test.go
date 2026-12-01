package kernel

import "testing"

func TestBindAddressFromListenIP(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"0.0.0.0", ""},
		{"::", ""},
		{"::0", ""},
		{"  204.194.52.103  ", "204.194.52.103"},
		{"[2001:db8::1]", "2001:db8::1"},
		{"not-an-ip", ""},
	}
	for _, tc := range tests {
		if got := BindAddressFromListenIP(tc.in); got != tc.want {
			t.Fatalf("BindAddressFromListenIP(%q)=%q, want %q", tc.in, got, tc.want)
		}
	}
}
