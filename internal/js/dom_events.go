package js

/*
#include <JavaScriptCore/JavaScriptCore.h>

extern void _protectValue(JSContextRef ctx, JSValueRef value);
extern void _unprotectValue(JSContextRef ctx, JSValueRef value);
extern JSValueRef _callAsFunction(JSContextRef ctx, JSObjectRef func, JSObjectRef thisObj, size_t argCount, const JSValueRef args[], JSValueRef* exception);
extern JSValueRef _makeString(JSContextRef ctx, const char* value);
extern JSValueRef _makeBoolean(JSContextRef ctx, bool value);
extern JSValueRef _evaluate(JSContextRef ctx, const char* script, const char* sourceURL, JSValueRef* exception);
*/
import "C"
import (
	"time"
	"unsafe"
)

// InitEventSystem initializes the event system with a JSC context.
func InitEventSystem(ctx C.JSGlobalContextRef) {
	resetEventSystem()
	eventMu.Lock()
	eventCtx = ctx
	eventListeners = map[NodeID]map[string][]C.JSObjectRef{}
	eventMu.Unlock()
	MarkClean()
}

// resetEventSystem releases protected callbacks while their JSC context is alive.
func resetEventSystem() { resetEventSystemForContext(nil) }

func resetEventSystemForContext(expected C.JSGlobalContextRef) {
	eventMu.Lock()
	oldContext := eventCtx
	if expected != nil && oldContext != expected {
		eventMu.Unlock()
		return
	}
	for _, byType := range eventListeners {
		for _, callbacks := range byType {
			for _, callback := range callbacks {
				if oldContext != nil && callback != nil {
					C._unprotectValue(oldContext, jsObjToVal(callback))
				}
			}
		}
	}
	eventListeners = map[NodeID]map[string][]C.JSObjectRef{}
	eventCtx = nil
	eventMu.Unlock()

	timerMu.Lock()
	oldTimers := timers
	timers = nil
	firingTimers = map[int]bool{}
	nextTimerID = 0
	timerMu.Unlock()
	for _, timer := range oldTimers {
		if oldContext != nil && timer.Callback != nil {
			C._unprotectValue(oldContext, jsObjToVal(timer.Callback))
		}
	}
}

// AddEventListener registers a callback for an event on a node.
func AddEventListener(nodeID NodeID, eventType string, callback C.JSObjectRef) {
	addEventListener(nodeID, eventType, callback)
}

// RemoveEventListener removes a callback for an event on a node.
func RemoveEventListener(nodeID NodeID, eventType string, callback C.JSObjectRef) {
	removeEventListener(nodeID, eventType, callback)
}

// addEventListener registers a callback for an event on a node.
func addEventListener(nodeID NodeID, eventType string, callback C.JSObjectRef) {
	eventMu.Lock()
	defer eventMu.Unlock()

	if eventListeners[nodeID] == nil {
		eventListeners[nodeID] = map[string][]C.JSObjectRef{}
	}
	eventListeners[nodeID][eventType] = append(eventListeners[nodeID][eventType], callback)
	C._protectValue(eventCtx, jsObjToVal(callback))
}

// removeEventListener removes a callback for an event on a node.
func removeEventListener(nodeID NodeID, eventType string, callback C.JSObjectRef) {
	eventMu.Lock()
	defer eventMu.Unlock()

	byType, ok := eventListeners[nodeID]
	if !ok {
		return
	}
	callbacks, ok := byType[eventType]
	if !ok {
		return
	}
	for i, cb := range callbacks {
		if cb == callback {
			byType[eventType] = append(callbacks[:i], callbacks[i+1:]...)
			C._unprotectValue(eventCtx, jsObjToVal(cb))
			break
		}
	}
}

// dispatchEvent fires an event on a node, calling all registered listeners.
func dispatchEvent(nodeID NodeID, eventType string) {
	dispatchEventOn(nodeID, eventType, nil, nil)
}

// dispatchEventOn fires eventType on a node. Listeners run with target as
// `this`; event, when non-nil, is the script-created Event object, otherwise a
// fresh one is built. It reports false when a listener called preventDefault.
// A listener removed by an earlier listener of the same dispatch is skipped.
func dispatchEventOn(nodeID NodeID, eventType string, target, event C.JSObjectRef) bool {
	eventMu.Lock()
	ctx := C.JSContextRef(eventCtx)
	var cbs []C.JSObjectRef
	if ctx != nil {
		// Copy so JS callbacks can add or remove listeners without the lock held.
		cbs = append(cbs, eventListeners[nodeID][eventType]...)
	}
	eventMu.Unlock()
	if ctx == nil {
		return true
	}
	if len(cbs) == 0 {
		return !jsEventFlag(ctx, event, "defaultPrevented")
	}

	var eventVal C.JSValueRef
	if event != nil {
		eventVal = jsObjToVal(event)
	} else {
		eventVal = makeEventObject(ctx, eventType)
	}
	C._protectValue(ctx, eventVal)
	defer C._unprotectValue(ctx, eventVal)
	eventObj := C.JSValueToObject(ctx, eventVal, nil)
	if eventObj != nil && target != nil {
		jsSetProp(ctx, eventObj, "target", jsObjToVal(target))
		jsSetProp(ctx, eventObj, "currentTarget", jsObjToVal(target))
	}

	for _, cb := range cbs {
		if !listenerRegistered(nodeID, eventType, cb) {
			continue
		}
		var exc C.JSValueRef
		C._callAsFunction(ctx, cb, target, 1, &eventVal, &exc)
		if jsEventFlag(ctx, eventObj, "_immediateStopped") {
			break
		}
	}
	return !jsEventFlag(ctx, eventObj, "defaultPrevented")
}

func listenerRegistered(nodeID NodeID, eventType string, callback C.JSObjectRef) bool {
	eventMu.Lock()
	defer eventMu.Unlock()
	for _, cb := range eventListeners[nodeID][eventType] {
		if cb == callback {
			return true
		}
	}
	return false
}

// jsEventFlag reads a boolean property of an event object (false when absent).
func jsEventFlag(ctx C.JSContextRef, obj C.JSObjectRef, name string) bool {
	if obj == nil {
		return false
	}
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	prop := C.JSStringCreateWithUTF8CString(cname)
	defer C.JSStringRelease(prop)
	value := C.JSObjectGetProperty(ctx, obj, prop, nil)
	return value != nil && bool(C.JSValueToBoolean(ctx, value))
}

func jsSetProp(ctx C.JSContextRef, obj C.JSObjectRef, name string, value C.JSValueRef) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	prop := C.JSStringCreateWithUTF8CString(cname)
	defer C.JSStringRelease(prop)
	C.JSObjectSetProperty(ctx, obj, prop, value, C.kJSPropertyAttributeNone, nil)
}

// fallbackEventScript builds the minimal Event used when the DOM API script
// (which defines __abyssMakeEvent) is not loaded.
const fallbackEventScript = `({defaultPrevented:false,_immediateStopped:false,` +
	`preventDefault:function(){this.defaultPrevented=true;},` +
	`stopPropagation:function(){},` +
	`stopImmediatePropagation:function(){this._immediateStopped=true;}})`

// makeEventObject creates a JS event object of the given type. The type is
// passed as a value, never spliced into script text. The DOM API's
// __abyssMakeEvent builds it; without that API a minimal object is used.
func makeEventObject(ctx C.JSContextRef, eventType string) C.JSValueRef {
	ctype := C.CString(eventType)
	defer C.free(unsafe.Pointer(ctype))
	typeVal := C._makeString(ctx, ctype)

	global := C.JSContextGetGlobalObject(ctx)
	cname := C.CString("__abyssMakeEvent")
	defer C.free(unsafe.Pointer(cname))
	prop := C.JSStringCreateWithUTF8CString(cname)
	defer C.JSStringRelease(prop)
	factory := C.JSObjectGetProperty(ctx, global, prop, nil)
	if factory != nil && bool(C.JSValueIsObject(ctx, factory)) {
		if fn := C.JSValueToObject(ctx, factory, nil); fn != nil && bool(C.JSObjectIsFunction(ctx, fn)) {
			var exc C.JSValueRef
			if result := C._callAsFunction(ctx, fn, nil, 1, &typeVal, &exc); result != nil && exc == nil {
				return result
			}
		}
	}

	cjs := C.CString(fallbackEventScript)
	defer C.free(unsafe.Pointer(cjs))
	var exc C.JSValueRef
	result := C._evaluate(ctx, cjs, nil, &exc)
	if result == nil {
		return C.JSValueMakeNull(ctx)
	}
	if obj := C.JSValueToObject(ctx, result, nil); obj != nil {
		jsSetProp(ctx, obj, "type", typeVal)
	}
	return result
}

// maxTimers bounds live timers (pending plus currently firing) per page so a
// script that keeps scheduling cannot grow memory without limit.
const maxTimers = 1024

// firingTimers tracks timers taken out of `timers` for the current
// ProcessTimers pass: true while the timer is live, false once a callback
// cleared it. It is guarded by timerMu and empty between passes.
var firingTimers = map[int]bool{}

// setTimeout registers a callback to be called after delayMs milliseconds.
// It returns 0 when the callback was not scheduled.
func setTimeout(callback C.JSObjectRef, delayMs int) int {
	return addTimer(callback, delayMs, false)
}

// setInterval registers a callback to be called every delayMs milliseconds.
// It returns 0 when the callback was not scheduled.
func setInterval(callback C.JSObjectRef, delayMs int) int {
	return addTimer(callback, delayMs, true)
}

func addTimer(callback C.JSObjectRef, delayMs int, repeat bool) int {
	if delayMs < 0 {
		delayMs = 0
	}
	timerMu.Lock()
	defer timerMu.Unlock()

	if len(timers)+len(firingTimers) >= maxTimers {
		return 0
	}
	nextTimerID++
	id := nextTimerID
	C._protectValue(eventCtx, jsObjToVal(callback))
	interval := time.Duration(delayMs) * time.Millisecond
	timers = append(timers, timer{
		ID:       id,
		Callback: callback,
		Deadline: time.Now().Add(interval),
		Interval: interval,
		Repeat:   repeat,
	})
	return id
}

// clearTimer cancels a timer by ID, including one that is firing right now:
// a firing timer is only marked cancelled and ProcessTimers releases it.
func clearTimer(id int) {
	timerMu.Lock()
	defer timerMu.Unlock()

	for i, t := range timers {
		if t.ID == id {
			C._unprotectValue(eventCtx, jsObjToVal(t.Callback))
			timers = append(timers[:i], timers[i+1:]...)
			return
		}
	}
	if _, firing := firingTimers[id]; firing {
		firingTimers[id] = false
	}
}

// ProcessTimers executes all ready timers. Must be called with current context active.
//
// Timers scheduled by a callback wait for the next pass. A timer cleared by
// its own callback or by an earlier callback of the same pass does not run
// again; every protected callback is unprotected exactly once.
func ProcessTimers() bool {
	eventMu.Lock()
	ctx := eventCtx
	eventMu.Unlock()
	if ctx == nil {
		return false
	}

	timerMu.Lock()
	now := time.Now()
	var ready []timer
	var remaining []timer
	for _, t := range timers {
		if now.After(t.Deadline) || now.Equal(t.Deadline) {
			ready = append(ready, t)
			firingTimers[t.ID] = true
		} else {
			remaining = append(remaining, t)
		}
	}
	timers = remaining
	timerMu.Unlock()

	if len(ready) == 0 {
		return false
	}

	executed := false
	for _, t := range ready {
		timerMu.Lock()
		live := firingTimers[t.ID]
		timerMu.Unlock()

		if live {
			var exc C.JSValueRef
			C._callAsFunction(ctx, t.Callback, nil, 0, nil, &exc)
			executed = true
		}

		eventMu.Lock()
		sameContext := eventCtx == ctx
		eventMu.Unlock()

		timerMu.Lock()
		stillLive := firingTimers[t.ID]
		delete(firingTimers, t.ID)
		if stillLive && t.Repeat && sameContext {
			t.Deadline = time.Now().Add(t.Interval)
			timers = append(timers, t)
			timerMu.Unlock()
			continue
		}
		timerMu.Unlock()
		if sameContext {
			C._unprotectValue(ctx, jsObjToVal(t.Callback))
		}
	}
	return executed
}
