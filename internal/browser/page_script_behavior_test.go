package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// scriptedPage is a page loaded through the real tab pipeline (fetch, parse,
// JavaScriptCore, layout, render) whose timers the test advances by hand.
type scriptedPage struct {
	t     *testing.T
	tabID uint64
	url   string
	css   []string
}

var nextScriptedTabID uint64 = 9000

func loadScripted(t *testing.T, html string) *scriptedPage {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	}))
	t.Cleanup(server.Close)

	nextScriptedTabID++
	page := &scriptedPage{t: t, tabID: nextScriptedTabID, url: server.URL}
	msg := loadTabPage(context.Background(), page.url, 200, page.tabID, 1)()
	loaded, ok := msg.(PageLoadedMsg)
	if !ok {
		t.Fatalf("load failed: %#v", msg)
	}
	page.css = loaded.ExternalCSS
	t.Cleanup(func() { closeJSCContextForTab(page.tabID) })
	return page
}

// advance waits long enough for 10 ms timers to be due, then runs one timer pass.
func (p *scriptedPage) advance() {
	p.t.Helper()
	time.Sleep(25 * time.Millisecond)
	processJSTimers(p.tabID, p.url)
}

// text re-renders the live DOM and returns the page text.
func (p *scriptedPage) text() string {
	p.t.Helper()
	msg := reRenderCmd(200, 1, p.tabID, 1, p.url, p.css)()
	rendered, ok := msg.(PageRenderedMsg)
	if !ok {
		p.t.Fatalf("re-render returned %#v", msg)
	}
	return strings.Join(rendered.Lines, "\n")
}

func (p *scriptedPage) expect(want string) {
	p.t.Helper()
	if got := p.text(); !strings.Contains(got, want) {
		p.t.Fatalf("page does not contain %q:\n%s", want, got)
	}
}

func scriptPage(script string) string {
	return `<!doctype html><html><head></head><body><p id="out">R=pending</p><script>` + script + `</script></body></html>`
}

func TestScriptsSeeBrowserGlobals(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var out = document.getElementById('out');
		var seen = [
			window === globalThis,
			typeof setTimeout, typeof clearTimeout, typeof setInterval, typeof clearInterval,
			typeof window.addEventListener, typeof document.addEventListener,
			typeof document.dispatchEvent, typeof Event, typeof CustomEvent,
			document.body.tagName, document.documentElement.tagName
		];
		out.textContent = 'R=' + seen.join(',');
	`))
	page.expect("R=true,function,function,function,function,function,function,function,function,function,BODY,HTML")
}

func TestLifecycleEventsRunInOrderAfterAllScripts(t *testing.T) {
	html := `<!doctype html><html><body><p id="out">R=pending</p>
		<script>
			var log = [];
			window.__log = log;
			log.push('script1:' + document.readyState);
			document.addEventListener('readystatechange', function () { log.push('rsc:' + document.readyState); });
			document.addEventListener('DOMContentLoaded', function (e) {
				log.push('dcl:' + document.readyState + ':' + (this === document) + ':' + (e.target === document));
			});
			window.addEventListener('DOMContentLoaded', function () { log.push('dcl-window'); });
			window.addEventListener('load', function (e) {
				log.push('load:' + document.readyState + ':' + (this === window));
				document.getElementById('out').textContent = 'R=' + log.join('|');
			});
		</script>
		<script>window.__log.push('script2:' + document.readyState);</script>
		</body></html>`
	page := loadScripted(t, html)
	page.expect("R=script1:loading|script2:loading|rsc:interactive|dcl:interactive:true:true|dcl-window|rsc:complete|load:complete:true")
}

func TestLoadEventsFireOnceAndHandlersMayThrow(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var n = 0;
		window.addEventListener('load', function () { throw new Error('boom'); });
		window.addEventListener('load', function () { n++; document.getElementById('out').textContent = 'R=' + n; });
		window.onload = function () { n += 10; };
	`))
	page.expect("R=11")
	page.advance()
	page.expect("R=11")
}

func TestElementEventsKeepThisPreventDefaultAndStopImmediate(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var el = document.createElement('div');
		var log = [];
		function first(e) {
			log.push('first:' + (this === el) + ':' + (e.currentTarget === el) + ':' + e.type);
			e.preventDefault();
		}
		function removed() { log.push('removed'); }
		function stopper(e) { log.push('stopper'); e.stopImmediatePropagation(); }
		function never() { log.push('never'); }
		el.addEventListener('ping', first);
		el.addEventListener('ping', function () { el.removeEventListener('ping', removed); });
		el.addEventListener('ping', removed);
		el.addEventListener('ping', stopper);
		el.addEventListener('ping', never);

		var plain = new Event('ping');
		var plainResult = el.dispatchEvent(plain);
		var cancelable = new Event('ping', { cancelable: true });
		var cancelResult = el.dispatchEvent(cancelable);
		log.push('results:' + plainResult + ':' + cancelResult + ':' + plain.defaultPrevented + ':' + cancelable.defaultPrevented);

		var detailSeen;
		el.addEventListener('custom', function (e) { detailSeen = e.detail && e.detail.id; });
		el.dispatchEvent(new CustomEvent('custom', { detail: { id: 7 } }));
		log.push('detail:' + detailSeen);
		document.getElementById('out').textContent = 'R=' + log.join('|');
	`))
	page.expect("R=first:true:true:ping|stopper|first:true:true:ping|stopper|results:true:false:false:true|detail:7")
}

func TestClickRunsListenersWithElementAsThis(t *testing.T) {
	page := loadScripted(t, `<!doctype html><html><body><button id="b">go</button><p id="out">R=pending</p><script>
		var b = document.getElementById('b');
		var seen = [];
		b.addEventListener('click', function (e) { seen.push(this.id + ':' + e.type + ':' + (e.target === this)); });
		b.click();
		b.click();
		document.getElementById('out').textContent = 'R=' + seen.join(',');
	</script></body></html>`)
	page.expect("R=b:click:true,b:click:true")
}

func TestDocumentListenerOnceAndRemove(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var log = [];
		function a() { log.push('a'); }
		function b() { log.push('b'); }
		document.addEventListener('tick', a);
		document.addEventListener('tick', a);
		document.addEventListener('tick', b, { once: true });
		document.dispatchEvent(new Event('tick'));
		document.dispatchEvent(new Event('tick'));
		document.removeEventListener('tick', a);
		document.dispatchEvent(new Event('tick'));
		document.getElementById('out').textContent = 'R=' + log.join('');
	`))
	page.expect("R=aba")
}

func TestIntervalCanClearItselfInsideItsCallback(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var runs = 0;
		var id = setInterval(function () {
			runs++;
			document.getElementById('out').textContent = 'R=' + runs;
			if (runs === 2) clearInterval(id);
		}, 10);
	`))
	for i := 0; i < 8; i++ {
		page.advance()
	}
	page.expect("R=2")
}

func TestClearTimeoutFromAnotherDueCallbackStopsIt(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var log = [];
		var victim;
		setTimeout(function () { log.push('a'); clearTimeout(victim); }, 10);
		victim = setTimeout(function () { log.push('victim'); }, 10);
		setTimeout(function () { log.push('c'); document.getElementById('out').textContent = 'R=' + log.join(','); }, 10);
	`))
	page.advance()
	page.advance()
	page.expect("R=a,c")
}

func TestClearIntervalFromAnotherDueCallbackStopsRepeats(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var log = [];
		var repeating;
		setTimeout(function () { clearInterval(repeating); }, 10);
		repeating = setInterval(function () { log.push('x'); document.getElementById('out').textContent = 'R=' + log.length; }, 10);
	`))
	for i := 0; i < 6; i++ {
		page.advance()
	}
	page.expect("R=pending")
}

func TestTimersCreatedByTimersAndExtraArguments(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var log = [];
		setTimeout(function (a, b) {
			log.push('outer:' + a + b);
			setTimeout(function () {
				log.push('inner');
				document.getElementById('out').textContent = 'R=' + log.join(',');
			}, 10);
		}, 10, 'x', 'y');
	`))
	page.advance()
	page.expect("R=pending")
	page.advance()
	page.expect("R=outer:xy,inner")
}

func TestCancelledTimerCanBeScheduledAgain(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var id = setTimeout(function () { document.getElementById('out').textContent = 'R=old'; }, 10);
		clearTimeout(id);
		setTimeout(function () { document.getElementById('out').textContent = 'R=new'; }, 10);
		clearTimeout(undefined);
		clearInterval(null);
		clearTimeout(123456);
	`))
	page.advance()
	page.expect("R=new")
}

func TestTimerCountIsBounded(t *testing.T) {
	page := loadScripted(t, scriptPage(`
		var accepted = 0;
		for (var i = 0; i < 3000; i++) { if (setInterval(function () {}, 1000) !== 0) accepted++; }
		document.getElementById('out').textContent = 'R=' + (accepted < 3000) + ':' + (accepted > 0);
	`))
	page.expect("R=true:true")
}

func TestClosingTabDropsItsTimers(t *testing.T) {
	first := loadScripted(t, scriptPage(`
		setInterval(function () { document.getElementById('out').textContent = 'R=first-ran'; }, 10);
	`))
	second := loadScripted(t, scriptPage(`
		var runs = 0;
		setInterval(function () { runs++; document.getElementById('out').textContent = 'R=second' + runs; }, 10);
	`))
	closeJSCContextForTab(first.tabID)
	second.advance()
	second.expect("R=second1")
	if processJSTimers(first.tabID, first.url) {
		t.Fatal("closed tab still processed timers")
	}
}
