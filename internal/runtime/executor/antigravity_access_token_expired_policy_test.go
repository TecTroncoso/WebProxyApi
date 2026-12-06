package executor

import (
	"net/http"
	"testing"
)

func TestParseAntigravityPolicyErrorForStatusExcludesRefreshableAccessTokenExpiredOn401(t *testing.T) {
	expired401 := []byte(`{"error":{"code":401,"status":"UNAUTHENTICATED","message":"Access token expired.","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"ACCESS_TOKEN_EXPIRED"}]}}`)
	if reason, credentialTerminal, requestTerminal := parseAntigravityPolicyErrorForStatus(http.StatusUnauthorized, expired401); reason != "" || credentialTerminal || requestTerminal {
		t.Fatalf("401 ACCESS_TOKEN_EXPIRED = (%q, %v, %v), want empty/false/false", reason, credentialTerminal, requestTerminal)
	}
	if antigravityReadErrorRetryBlocked(http.StatusUnauthorized, nil, expired401) {
		t.Fatal("antigravityReadErrorRetryBlocked(401 ACCESS_TOKEN_EXPIRED) = true, want false")
	}

	billing401 := []byte(`{"error":{"code":401,"status":"UNAUTHENTICATED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"BILLING_DISABLED"}]}}`)
	if reason, credentialTerminal, requestTerminal := parseAntigravityPolicyErrorForStatus(http.StatusUnauthorized, billing401); reason != "BILLING_DISABLED" || !credentialTerminal || requestTerminal {
		t.Fatalf("401 BILLING_DISABLED = (%q, %v, %v), want BILLING_DISABLED/true/false", reason, credentialTerminal, requestTerminal)
	}

	if reason, credentialTerminal, requestTerminal := parseAntigravityPolicyErrorForStatus(http.StatusForbidden, expired401); reason != "ACCESS_TOKEN_EXPIRED" || !credentialTerminal || requestTerminal {
		t.Fatalf("403 ACCESS_TOKEN_EXPIRED = (%q, %v, %v), want ACCESS_TOKEN_EXPIRED/true/false", reason, credentialTerminal, requestTerminal)
	}
}
