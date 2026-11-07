'use strict'

// ---- events ---------------------------------------------------------------
//
// Element listeners live in Go (see addEventListener in element.js). The
// document and window targets, and the Event objects shared by both, live here.

function Event(type, init) {
    if (arguments.length < 1) {
        throw new TypeError('Event requires a type')
    }
    this.type = String(type)
    this.bubbles = !!(init && init.bubbles)
    this.cancelable = !!(init && init.cancelable)
    this.defaultPrevented = false
    this.target = null
    this.currentTarget = null
    this.timeStamp = Date.now()
    this._immediateStopped = false
}

Event.prototype.preventDefault = function() {
    if (this.cancelable) this.defaultPrevented = true
}
Event.prototype.stopPropagation = function() {}
Event.prototype.stopImmediatePropagation = function() {
    this._immediateStopped = true
}

function CustomEvent(type, init) {
    Event.call(this, type, init)
    this.detail = init && init.detail !== undefined ? init.detail : null
}
CustomEvent.prototype = Object.create(Event.prototype)
CustomEvent.prototype.constructor = CustomEvent

Object.defineProperty(globalThis, 'Event', { value: Event, writable: true, configurable: true })
Object.defineProperty(globalThis, 'CustomEvent', { value: CustomEvent, writable: true, configurable: true })

// The Go side builds events for element dispatches through this factory.
Object.defineProperty(globalThis, '__abyssMakeEvent', {
    value: function(type) { return new Event(type, { bubbles: true, cancelable: true }) },
    configurable: true,
})

// installEventTarget adds addEventListener, removeEventListener and
// dispatchEvent to target. Listeners run in registration order with `this`
// bound to the target; an `on<type>` property runs first. A throwing listener
// does not stop the others.
function installEventTarget(target) {
    var registry = Object.create(null)

    function isListener(fn) {
        return typeof fn === 'function' || (fn !== null && typeof fn === 'object' && typeof fn.handleEvent === 'function')
    }

    function invoke(fn, event) {
        if (typeof fn === 'function') fn.call(target, event)
        else fn.handleEvent(event)
    }

    Object.defineProperties(target, {
        addEventListener: {
            configurable: true,
            writable: true,
            value: function addEventListener(type, fn, options) {
                if (!isListener(fn)) return
                type = String(type)
                var list = registry[type] || (registry[type] = [])
                for (var i = 0; i < list.length; i++) {
                    if (list[i].fn === fn) return
                }
                list.push({ fn: fn, once: !!(options && typeof options === 'object' && options.once) })
            },
        },

        removeEventListener: {
            configurable: true,
            writable: true,
            value: function removeEventListener(type, fn) {
                var list = registry[String(type)]
                if (!list) return
                for (var i = 0; i < list.length; i++) {
                    if (list[i].fn === fn) {
                        list.splice(i, 1)
                        return
                    }
                }
            },
        },

        dispatchEvent: {
            configurable: true,
            writable: true,
            value: function dispatchEvent(event) {
                if (!event || typeof event.type !== 'string') {
                    throw new TypeError('dispatchEvent requires an Event')
                }
                if (event.target === null || event.target === undefined) event.target = target
                event.currentTarget = target
                event._immediateStopped = false

                var handler = target['on' + event.type]
                if (typeof handler === 'function') {
                    try { handler.call(target, event) } catch (e) {}
                }
                var list = (registry[event.type] || []).slice()
                for (var i = 0; i < list.length; i++) {
                    if (event._immediateStopped) break
                    var current = registry[event.type]
                    if (!current || current.indexOf(list[i]) < 0) continue
                    if (list[i].once) current.splice(current.indexOf(list[i]), 1)
                    try { invoke(list[i].fn, event) } catch (e) {}
                }
                event.currentTarget = null
                return !event.defaultPrevented
            },
        },
    })
}

// ---- timers ---------------------------------------------------------------

function toDelay(delay) {
    var n = Number(delay)
    return n > 0 ? Math.floor(n) : 0
}

function schedule(register, fn, delay, extra) {
    if (typeof fn !== 'function') return 0
    var callback = extra.length === 0
        ? function() { fn.call(globalThis) }
        : function() { fn.apply(globalThis, extra) }
    return register(callback, toDelay(delay))
}

Object.defineProperties(globalThis, {
    setTimeout: {
        configurable: true, writable: true,
        value: function setTimeout(fn, delay) {
            return schedule(__go_setTimeout, fn, delay, Array.prototype.slice.call(arguments, 2))
        },
    },
    setInterval: {
        configurable: true, writable: true,
        value: function setInterval(fn, delay) {
            return schedule(__go_setInterval, fn, delay, Array.prototype.slice.call(arguments, 2))
        },
    },
    clearTimeout: {
        configurable: true, writable: true,
        value: function clearTimeout(id) {
            if (id !== undefined && id !== null) __go_clearTimeout(Number(id))
        },
    },
    clearInterval: {
        configurable: true, writable: true,
        value: function clearInterval(id) {
            if (id !== undefined && id !== null) __go_clearInterval(Number(id))
        },
    },
})

// ---- document and window --------------------------------------------------

var readyState = 'loading'

function wrapFound(found) {
    return found && found.__go_id >= 0 ? makeElement(found) : null
}

globalThis.document = {
    get readyState() { return readyState },
    get body() { return wrapFound(__go_getBody()) },
    get documentElement() { return wrapFound(__go_documentQuerySelector('html')) },
    get head() { return wrapFound(__go_documentQuerySelector('head')) },

    createElement(tagName) {
        if (typeof tagName !== 'string' || tagName.trim() === '') {
            throw new TypeError('tagName must be a non-empty string')
        }

        var created = __go_createElement(tagName)
        return created && created.__go_id >= 0 ? makeElement(created) : null
    },

    getElementById(id) {
        if (typeof id !== 'string') {
            throw new TypeError('id must be a string')
        }

        var found = __go_getElementById(id)
        return found && found.__go_id >= 0 ? makeElement(found) : null
    },

    querySelector(selector) {
        var found = __go_documentQuerySelector(String(selector))
        return found && found.__go_id >= 0 ? makeElement(found) : null
    },
}

// window is the global object itself, as in a browser.
globalThis.window = globalThis
globalThis.self = globalThis

installEventTarget(globalThis.document)
installEventTarget(globalThis)

// __abyssFireLoad is called once by Go after every script has run. It moves
// document.readyState to interactive and complete and fires the matching
// events: readystatechange and DOMContentLoaded on document (DOMContentLoaded
// also reaches window), then readystatechange and load.
Object.defineProperty(globalThis, '__abyssFireLoad', {
    configurable: true,
    value: function() {
        if (readyState !== 'loading') return
        var doc = globalThis.document

        readyState = 'interactive'
        doc.dispatchEvent(new Event('readystatechange'))
        var ready = new Event('DOMContentLoaded', { bubbles: true })
        doc.dispatchEvent(ready)
        ready.target = doc
        globalThis.dispatchEvent(ready)

        readyState = 'complete'
        doc.dispatchEvent(new Event('readystatechange'))
        var loaded = new Event('load')
        loaded.target = doc
        globalThis.dispatchEvent(loaded)
    },
})
