package subgo

import (
	"testing"
	"time"
)

func TestCleanupPolicy(t *testing.T) {
	tests := []struct {
		value     string
		want      CleanupPolicy
		retention time.Duration
	}{
		{"never", CleanupNever, 0},
		{"daily", CleanupDaily, 24 * time.Hour},
		{"weekly", CleanupWeekly, 7 * 24 * time.Hour},
		{"on_import", CleanupOnImport, 0},
	}
	for _, test := range tests {
		policy, err := ParseCleanupPolicy(test.value)
		if err != nil {
			t.Fatalf("ParseCleanupPolicy(%q): %v", test.value, err)
		}
		if policy != test.want || policy.Retention() != test.retention {
			t.Fatalf("ParseCleanupPolicy(%q) = %q/%v", test.value, policy, policy.Retention())
		}
	}
	if _, err := ParseCleanupPolicy("sometimes"); err == nil {
		t.Fatal("invalid policy was accepted")
	}
}
