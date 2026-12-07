package model

import "testing"

func TestIsValidStatus(t *testing.T) {
	for _, status := range []Status{StatusNew, StatusProcessing, StatusCompleted, StatusCancelled} {
		if !IsValidStatus(status) {
			t.Errorf("status %q must be recognized", status)
		}
	}
	for _, status := range []Status{"", "unknown", "NEW"} {
		if IsValidStatus(status) {
			t.Errorf("status %q must be rejected", status)
		}
	}
}
