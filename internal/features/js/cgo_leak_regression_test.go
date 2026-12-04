package js

import "testing"

// Every Go string handed to JavaScriptCore is copied into C memory. A missing
// C.free per call is invisible to the Go race detector and to Go's GC, so these
// tests watch the process malloc footprint instead.

const leakBudgetBytes = 256 << 10

func TestBridgeCallsDoNotLeakCStrings(t *testing.T) {
	growth, err := checkBridgeCallsDoNotLeakCMemory(4000)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("malloc growth over 4000 iterations: %d bytes", growth)
	if growth > leakBudgetBytes {
		t.Fatalf("bridge calls leaked %d bytes of C memory (budget %d)", growth, leakBudgetBytes)
	}
}

func TestContextChurnDoesNotLeakMemoryOrState(t *testing.T) {
	growth, err := checkContextChurnDoesNotLeak(150)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("malloc growth over 150 context lifecycles: %d bytes", growth)
	if growth > 4*leakBudgetBytes {
		t.Fatalf("context lifecycle leaked %d bytes of C memory (budget %d)", growth, 4*leakBudgetBytes)
	}
	if timers, listeners := protectedTimerAndListenerCount(); timers != 0 || listeners != 0 {
		t.Fatalf("closed contexts left %d timers and %d listeners registered", timers, listeners)
	}
}
