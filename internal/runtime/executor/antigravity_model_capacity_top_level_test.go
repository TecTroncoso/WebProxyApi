package executor

import "testing"

func TestAntigravityModelCapacityExhaustedAcceptsTopLevelDetails(t *testing.T) {
	bodies := []string{
		`{"code":429,"details":[{"reason":"MODEL_CAPACITY_EXHAUSTED"}]}`,
		`{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"MODEL_CAPACITY_EXHAUSTED"}]}`,
		`{"code":429,"status":"RESOURCE_EXHAUSTED","message":"DECODE_PREEMPTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"},{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"MODEL_CAPACITY_EXHAUSTED"}]}`,
	}
	for _, body := range bodies {
		if !hasAntigravityModelCapacityExhausted([]byte(body)) {
			t.Fatalf("hasAntigravityModelCapacityExhausted(%s) = false, want true", body)
		}
		if hasRetryable, hasNonCapacity := scanAntigravityErrorInfoDetails([]byte(body)); !hasRetryable && !hasNonCapacity {
			t.Fatalf("scanAntigravityErrorInfoDetails(%s) = (false, false), want details considered", body)
		}
	}

	arrayWrapped := `[{"code":429,"details":[{"reason":"MODEL_CAPACITY_EXHAUSTED"}]}]`
	if !hasAntigravityModelCapacityExhausted([]byte(arrayWrapped)) {
		t.Fatalf("hasAntigravityModelCapacityExhausted(%s) = false, want true", arrayWrapped)
	}

	if hasAntigravityModelCapacityExhausted([]byte(`{"code":429,"details":[{"@type":"type.googleapis.com/example.OtherDetail","reason":"MODEL_CAPACITY_EXHAUSTED"}]}`)) {
		t.Fatal("non-ErrorInfo detail must not count as MODEL_CAPACITY_EXHAUSTED")
	}
}

func TestClassifyPartialAntigravity429ErrorInfoAcceptsTopLevelDetails(t *testing.T) {
	hasRetryable, hasNonCapacity := classifyPartialAntigravity429ErrorInfo([]byte(`{"code":429,"status":"RESOURCE_EXHAUSTED","message":"DECODE_PREEMPTED","details":[{"reason":"MODEL_CAPACITY_EXHAUSTED"`))
	if !hasRetryable || hasNonCapacity {
		t.Fatalf("classifyPartialAntigravity429ErrorInfo(top-level truncated details) = (%v, %v), want retryable capacity only", hasRetryable, hasNonCapacity)
	}
}
