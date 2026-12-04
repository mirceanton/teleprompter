package auth

import "testing"

func TestClaimContains(t *testing.T) {
	tests := []struct {
		name  string
		claim any
		want  bool
	}{
		{"list match", []any{"a", "youtube"}, true},
		{"list miss", []any{"a", "b"}, false},
		{"string match", "youtube", true},
		{"string miss", "other", false},
		{"nil", nil, false},
		{"wrong type", 42.0, false},
		{"mixed list", []any{1.0, "youtube"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := claimContains(tt.claim, "youtube"); got != tt.want {
				t.Errorf("claimContains(%v) = %v, want %v", tt.claim, got, tt.want)
			}
		})
	}
}
