package firewall

import (
	"context"
	"testing"
)

func TestRemoveNonExistentWinRuleSucceeds(t *testing.T) {
	mgr := NewManager(nil)
	if err := mgr.removeWinRule(context.Background(), "MSP-nonexistent-unit-test-rule"); err != nil {
		t.Fatalf("removeWinRule on non-existent rule should not fail, got: %v", err)
	}
}
