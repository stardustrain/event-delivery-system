package origin

import (
	"testing"
)

func TestSameHost(t *testing.T) {
	tests := []struct {
		name         string
		requestHost  string
		headerOrigin string
		want         bool
	}{
		{
			name:         "same host with port",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "http://127.0.0.1:8080",
			want:         true,
		},
		{
			name:         "same host different scheme",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "https://127.0.0.1:8080",
			want:         true,
		},
		{
			name:         "different host",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "http://evil.example.com:8080",
			want:         false,
		},
		{
			name:         "same host different port",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "http://127.0.0.1:9090",
			want:         true,
		},
		{
			name:         "missing origin header",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "",
			want:         false,
		},
		{
			name:         "non browser origin",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "null",
			want:         false,
		},
		{
			name:         "origin with path",
			requestHost:  "127.0.0.1:8080",
			headerOrigin: "http://127.0.0.1:8080/app",
			want:         false,
		},
		{
			name:         "request host without port",
			requestHost:  "localhost",
			headerOrigin: "http://localhost",
			want:         true,
		},
		{
			name:         "ipv6 bracket",
			requestHost:  "[::1]:8080",
			headerOrigin: "http://[::1]:8080",
			want:         true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SameHost(tt.requestHost, tt.headerOrigin); got != tt.want {
				t.Fatalf("SameHost(%q, %q) = %v, want %v", tt.requestHost, tt.headerOrigin, got, tt.want)
			}
		})
	}
}
