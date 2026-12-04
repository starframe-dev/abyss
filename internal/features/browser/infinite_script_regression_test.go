package browser

import (
	"strings"
	"testing"
	"time"

	"github.com/starframe-dev/abyss/internal/features/js"
)

// watchdog fails the test when fn does not return in time. A hung script would
// otherwise stall the whole test binary instead of failing it.
func watchdog(t *testing.T, name string, limit time.Duration, fn func()) time.Duration {
	t.Helper()
	done := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		return time.Since(start)
	case <-time.After(limit):
		t.Fatalf("%s did not return within %v: an endless script blocks the browser", name, limit)
		return 0
	}
}

func withScriptLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	old := js.SetScriptTimeLimit(limit)
	t.Cleanup(func() { js.SetScriptTimeLimit(old) })
}

func TestEndlessInlineScriptDoesNotBlockPageLoad(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	var page *scriptedPage
	elapsed := watchdog(t, "page load", 20*time.Second, func() {
		page = loadScripted(t, `<!doctype html><html><body><p id="out">R=pending</p>
			<script>while (true) {}</script>
			<script>document.getElementById('out').textContent = 'R=next script ran';</script>
			<script>for (;;) { var x = 1; }</script>
			<script>window.addEventListener('load', function () {
				document.getElementById('out').textContent += ' load:' + document.readyState;
			});</script>
		</body></html>`)
	})
	t.Logf("page with endless scripts loaded in %v", elapsed)
	page.expect("R=next script ran load:complete")
}

func TestEndlessScriptCannotBeCaughtOrSurvivedByTryCatch(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	page := loadScripted(t, `<!doctype html><html><body><p id="out">R=pending</p>
		<script>
			try { while (true) {} } catch (e) { document.getElementById('out').textContent = 'R=caught'; }
			finally { document.getElementById('out').textContent = 'R=finally'; }
		</script>
		<script>document.getElementById('out').textContent += '+alive';</script>
	</body></html>`)
	got := page.text()
	if want := "R=pending+alive"; !strings.Contains(got, want) {
		t.Fatalf("endless loop must be terminated without running catch/finally; want %q in:\n%s", want, got)
	}
}

func TestEndlessTimerCallbackDoesNotBlockTimers(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	page := loadScripted(t, scriptPage(`
		setTimeout(function () { while (true) {} }, 10);
		setTimeout(function () { document.getElementById('out').textContent = 'R=later timer ran'; }, 10);
	`))
	watchdog(t, "timer pass", 20*time.Second, page.advance)
	page.expect("R=later timer ran")
}

func TestEndlessIntervalKeepsFiringAfterTermination(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	page := loadScripted(t, scriptPage(`
		var runs = 0;
		setInterval(function () {
			runs++;
			document.getElementById('out').textContent = 'R=run' + runs;
			if (runs === 1) { while (true) {} }
		}, 10);
	`))
	watchdog(t, "first interval pass", 20*time.Second, page.advance)
	page.advance()
	page.expect("R=run2")
}

func TestEndlessEventListenerDoesNotBlockClick(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	page := loadScripted(t, `<!doctype html><html><body><button id="b">go</button><p id="out">R=pending</p>
		<script>document.getElementById('b').addEventListener('click', function () { while (true) {} });</script>
		<script>document.getElementById('b').click();</script>
		<script>document.getElementById('out').textContent = 'R=after click';</script>
	</body></html>`)
	page.expect("R=after click")
}

func TestEndlessScriptInOneTabDoesNotStallAnother(t *testing.T) {
	withScriptLimit(t, 300*time.Millisecond)
	hung := loadScripted(t, scriptPage(`while (true) {}`))
	other := loadScripted(t, scriptPage(`
		setTimeout(function () { document.getElementById('out').textContent = 'R=second tab alive'; }, 10);
	`))
	watchdog(t, "second tab timers", 20*time.Second, other.advance)
	other.expect("R=second tab alive")

	watchdog(t, "closing the hung tab", 20*time.Second, func() { closeJSCContextForTab(hung.tabID) })
	if processJSTimers(hung.tabID, hung.url) {
		t.Fatal("closed tab still ran timers")
	}
}

func TestScriptLimitDoesNotCutOffNormalWork(t *testing.T) {
	withScriptLimit(t, 2*time.Second)
	page := loadScripted(t, scriptPage(`
		var sum = 0;
		for (var i = 0; i < 3000000; i++) { sum += i % 7; }
		document.getElementById('out').textContent = 'R=sum' + sum;
	`))
	// 428571 full cycles of 0..6 (sum 21) plus the leftover 0+1+2.
	page.expect("R=sum8999994")
}
