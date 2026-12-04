# Abyss

TUI browser that renders a supported subset of web pages as **ANSI color art**.

Abyss has a custom HTML/CSS layout engine (not a full browser implementation): it computes
basic block, Flexbox, Grid, and absolute positioning, draws backgrounds and borders into a
bounded pixel framebuffer, then converts pixels into colored block characters (█▄▀) with
ANSI truecolor escape codes.

## Architecture

```
HTML + CSS → DOM Parser → CSS Engine (cascade, specificity)
    ↓
Layout Engine (box model, flexbox, grid, absolute positioning)
    ↓
Pixel Framebuffer (800px viewport, backgrounds, borders, border-radius)
    ↓
ANSI Color Art (2×1 pixel blocks → █▄▀ with truecolor codes)
    ↓
Bubble Tea TUI (viewport, scrolling)
```

## Usage

```bash
go run .
```

Or build and run:

```bash
go build -o abyss .
./abyss
```

For a non-interactive ANSI dump:

```bash
go run . --headless-dump /tmp/page.ansi --url https://example.com --width 120
```

## Controls

| Key | Action |
|-----|--------|
| `Ctrl+L` | Focus address bar |
| `Enter` | Load URL |
| `↑/↓` `PgUp/PgDn` | Scroll page |
| `q` / `Ctrl+C` | Quit |

## Supported CSS (subset)

- **Display**: `block`, `inline`, `flex`, `grid`, `none`
- **Position**: `static`, `relative`, `absolute`
- **Box Model**: `width`, `height`, `margin`, `padding`, `border`
- **Visual**: `background-color`, inherited `color`, `border-radius`, `z-index`, `overflow`
- **Cascade**: specificity, inline declarations, `!important`, and CSS custom properties
- **Conditions**: screen `min-width` / `max-width` queries in CSS pixels (including stylesheet `media` attributes); simple `@supports` checks for `display` and `position`
- **Flexbox**: basic row/column direction, grow/shrink, and justify-content distribution
- **Grid**: bounded `px`, percentage, `fr`, and repeat tracks; basic gaps

This is intentionally a subset; unsupported `@supports` declarations, other nested at-rules
(such as `@container` and `@layer`), and unimplemented media features are ignored. Grid `fr` row distribution needs a definite container height, while auto-height
rows use content sizes. Intrinsic sizing, browser-default styles and complex CSS are not
fully implemented.

## Project Structure

```
├── internal/
│   ├── application/bootstrap/ # Application composition and TUI startup
│   ├── features/
│   │   ├── browser/           # Browser feature and Bubble Tea TUI
│   │   ├── dom/               # HTML → DOM tree
│   │   ├── css/               # CSS parsing and computed styles
│   │   ├── js/                # Page JavaScript and DOM bridge
│   │   ├── layout/            # CSS box, flex, grid and absolute layout
│   │   ├── render/            # Layout tree → pixel framebuffer
│   │   ├── ascii/             # Framebuffer → ANSI color art
│   │   └── asciirender/       # Raster image decoding and quantization
│   └── platform/
│       ├── cellmetrics/       # Terminal cell geometry
│       ├── fetcher/           # HTTP transport
│       ├── framebuffer/       # Bounded RGB pixel buffer
│       └── pixelcolor/        # Renderer-neutral RGB color contract
├── main.go                   # Thin CLI entrypoint
└── docs/architecture.md      # Layer and dependency rules
```

## Testing

```bash
go test ./... -v
```

### E2E TUI Tests (CueTTY)

Real PTY-based tests using [cue-tty](https://github.com/starframe-dev/cue-tty):

```bash
go test ./internal/features/browser -run TestAbyss_E2E -v
```

Tests use deterministic local HTTP fixtures rather than relying on live websites. They verify:
- Initial address bar render
- Page loading and block stacking
- Large viewport / truecolor output
- Error page and clean exit via `q`

## Resource limits and known limitations

Network responses, DOM size/depth, CSS tracks, image dimensions/cache, and page resource
counts are bounded. Each tab retains its own JavaScriptCore context and DOM/event/timer
bridge state; JavaScript execution is serialized across tabs. Synchronous scripts cannot
be safely preempted, so a non-terminating script can still block the process and other tabs.
Do not use Abyss for untrusted sites if that risk is unacceptable.
