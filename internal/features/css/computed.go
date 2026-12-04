// Computed style computation: cascade, specificity, and value parsing.
package css

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/starframe-dev/abyss/internal/features/dom"
)

// cached is a global cache of computed styles keyed by document.
var cached struct {
	sync.Mutex
	doc           *dom.Node
	styles        map[*dom.Node]ComputedStyle
	viewportWidth float64
}

// Compute computes computed styles for all nodes in the document.
// Results are cached and reused if the document hasn't changed.
func Compute(doc *dom.Node) map[*dom.Node]ComputedStyle {
	return ComputeAtWidth(doc, 0)
}

// ComputeAtWidth computes styles for a viewport of the given CSS-pixel width.
func ComputeAtWidth(doc *dom.Node, viewportWidth float64) map[*dom.Node]ComputedStyle {
	return computeWithExtra(doc, nil, viewportWidth)
}

// ComputeWithExternal computes styles with additional external CSS strings.
func ComputeWithExternal(doc *dom.Node, externalCSS []string) map[*dom.Node]ComputedStyle {
	return ComputeWithExternalAtWidth(doc, externalCSS, 0)
}

// ComputeWithExternalAtWidth computes styles using external CSS and viewport width.
func ComputeWithExternalAtWidth(doc *dom.Node, externalCSS []string, viewportWidth float64) map[*dom.Node]ComputedStyle {
	return computeWithExtra(doc, externalCSS, viewportWidth)
}

func computeWithExtra(doc *dom.Node, externalCSS []string, viewportWidth float64) map[*dom.Node]ComputedStyle {
	cached.Lock()
	defer cached.Unlock()

	// Return cached result if document is the same and no external CSS
	if cached.doc == doc && cached.styles != nil && len(externalCSS) == 0 && cached.viewportWidth == viewportWidth {
		return cached.styles
	}

	styles := make(map[*dom.Node]ComputedStyle)

	allRules := collectRulesInSourceOrder(doc, externalCSS)

	// Compute styles recursively
	computeNode(doc, allRules, styles, nil, viewportWidth)

	// Cache for next call
	cached.doc = doc
	cached.styles = styles
	cached.viewportWidth = viewportWidth

	return styles
}

// collectRulesInSourceOrder gathers rules from <style> elements and linked
// stylesheets in the order those elements appear in the document, so that
// equal-specificity declarations resolve to the later one.
//
// externalCSS[i] is the (already media-wrapped) text of the i-th
// <link rel=stylesheet> in document order; an empty entry marks a sheet that
// failed to load or was skipped and keeps later sheets in their own position.
// Entries beyond the number of links are appended after all document sheets.
func collectRulesInSourceOrder(doc *dom.Node, externalCSS []string) []Rule {
	styleNodes := make(map[*dom.Node]bool)
	for _, n := range doc.FindStyleTags() {
		styleNodes[n] = true
	}
	linkNodes := make(map[*dom.Node]bool)
	for _, n := range doc.FindLinkStylesheets() {
		linkNodes[n] = true
	}

	var rules []Rule
	linkIndex := 0
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		switch {
		case styleNodes[n]:
			cssText := n.TextContent()
			if media := strings.TrimSpace(n.GetAttr("media")); media != "" {
				cssText = "@media " + media + " {\n" + cssText + "\n}"
			}
			rules = append(rules, ParseStyleSheet(cssText)...)
		case linkNodes[n]:
			if linkIndex < len(externalCSS) && externalCSS[linkIndex] != "" {
				rules = append(rules, ParseStyleSheet(externalCSS[linkIndex])...)
			}
			linkIndex++
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(doc)

	for ; linkIndex < len(externalCSS); linkIndex++ {
		if externalCSS[linkIndex] != "" {
			rules = append(rules, ParseStyleSheet(externalCSS[linkIndex])...)
		}
	}
	return rules
}

// InvalidateCache clears the computed style cache.
// Should be called when DOM is modified via JS.
func InvalidateCache() {
	cached.Lock()
	defer cached.Unlock()
	cached.doc = nil
	cached.styles = nil
}

func computeNode(node *dom.Node, rules []Rule, styles map[*dom.Node]ComputedStyle, inheritedVars map[string]string, viewportWidth float64) {
	style := Default()
	if node.Parent != nil {
		if parentStyle, ok := styles[node.Parent]; ok {
			style.Color = parentStyle.Color
		}
	}
	variables := cloneVariables(inheritedVars)

	type matchedDeclaration struct {
		declaration Declaration
		specificity int
		inline      bool
	}
	var declarations []matchedDeclaration
	for _, rule := range rules {
		if !mediaQueryMatches(rule.MediaQuery, viewportWidth) || !supportsQueryMatches(rule.SupportsQuery) {
			continue
		}
		for _, selector := range rule.Selectors {
			if !nodeMatchesSelector(node, selector) {
				continue
			}
			for _, declaration := range rule.Declarations {
				declarations = append(declarations, matchedDeclaration{
					declaration: declaration,
					specificity: Specificity(selector),
				})
			}
		}
	}
	for _, declaration := range ParseInline(node.GetAttr("style")) {
		declarations = append(declarations, matchedDeclaration{
			declaration: declaration,
			inline:      true,
		})
	}

	// Apply lower-priority declarations first, preserving source order for ties.
	sort.SliceStable(declarations, func(i, j int) bool {
		left, right := declarations[i], declarations[j]
		if left.declaration.Important != right.declaration.Important {
			return !left.declaration.Important
		}
		if left.inline != right.inline {
			return !left.inline
		}
		return left.specificity < right.specificity
	})

	// Custom properties cascade before ordinary declarations so var() may
	// reference a declaration that appears later in source order.
	for _, matched := range declarations {
		declaration := matched.declaration
		if isCustomProperty(declaration.Property) {
			variables[strings.ToLower(strings.TrimSpace(declaration.Property))] = declaration.Value
		}
	}
	for _, matched := range declarations {
		declaration := matched.declaration
		if !isCustomProperty(declaration.Property) {
			applyDeclaration(&style, declaration.Property, resolveVariables(declaration.Value, variables))
		}
	}

	styles[node] = style

	// Recurse to children
	for _, child := range node.Children {
		computeNode(child, rules, styles, variables, viewportWidth)
	}
}

func mediaQueryMatches(query string, viewportWidth float64) bool {
	if len(query) > 256 {
		return false
	}
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return true
	}
	for _, alternative := range strings.Split(query, ",") {
		if mediaAlternativeMatches(strings.TrimSpace(alternative), viewportWidth) {
			return true
		}
	}
	return false
}

func mediaAlternativeMatches(query string, viewportWidth float64) bool {
	query = strings.TrimSpace(strings.TrimPrefix(query, "only "))
	if query == "all" || query == "screen" {
		return true
	}
	if strings.HasPrefix(query, "screen and ") {
		query = strings.TrimSpace(strings.TrimPrefix(query, "screen and "))
	} else if strings.HasPrefix(query, "all and ") {
		query = strings.TrimSpace(strings.TrimPrefix(query, "all and "))
	} else if query == "print" || strings.HasPrefix(query, "print and ") || strings.HasPrefix(query, "not ") {
		return false
	}
	if query == "" {
		return true
	}
	for len(query) > 0 {
		query = strings.TrimSpace(strings.TrimPrefix(query, "and "))
		if len(query) < 2 || query[0] != '(' {
			return false
		}
		end := strings.IndexByte(query, ')')
		if end < 0 {
			return false
		}
		feature := strings.TrimSpace(query[1:end])
		name, rawValue, ok := strings.Cut(feature, ":")
		if !ok || !strings.HasSuffix(strings.TrimSpace(rawValue), "px") {
			return false
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rawValue), "px")), 64)
		if err != nil {
			return false
		}
		switch strings.TrimSpace(name) {
		case "min-width":
			if viewportWidth < value {
				return false
			}
		case "max-width":
			if viewportWidth > value {
				return false
			}
		default:
			return false
		}
		query = strings.TrimSpace(query[end+1:])
	}
	return true
}

func supportsQueryMatches(query string) bool {
	if len(query) > 256 {
		return false
	}
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return true
	}
	if parts := strings.Split(query, " or "); len(parts) > 1 {
		for _, part := range parts {
			if supportsQueryMatches(part) {
				return true
			}
		}
		return false
	}
	if parts := strings.Split(query, " and "); len(parts) > 1 {
		for _, part := range parts {
			if !supportsQueryMatches(part) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(query, "not ") {
		return !supportsQueryMatches(strings.TrimSpace(strings.TrimPrefix(query, "not ")))
	}
	if strings.HasPrefix(query, "(") && strings.HasSuffix(query, ")") {
		query = strings.TrimSpace(query[1 : len(query)-1])
	}
	property, value, ok := strings.Cut(query, ":")
	if !ok {
		return false
	}
	property = strings.TrimSpace(property)
	value = strings.TrimSpace(value)
	switch property {
	case "display":
		return value == "block" || value == "inline" || value == "flex" || value == "grid" || value == "none"
	case "position":
		return value == "static" || value == "relative" || value == "absolute"
	default:
		return false
	}
}

func cloneVariables(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for name, value := range source {
		result[name] = value
	}
	return result
}

func isCustomProperty(property string) bool {
	return strings.HasPrefix(strings.TrimSpace(strings.ToLower(property)), "--")
}

const maxVariableResolutionDepth = 64

func resolveVariables(value string, variables map[string]string) string {
	if indexVar(value) < 0 {
		return value
	}
	resolved, valid := resolveVariablesWithStack(value, variables, make(map[string]bool), 0)
	if !valid {
		return ""
	}
	return resolved
}

func resolveVariablesWithStack(value string, variables map[string]string, resolving map[string]bool, depth int) (string, bool) {
	if depth >= maxVariableResolutionDepth {
		return "", false
	}
	for {
		start := indexVar(value)
		if start < 0 {
			return value, true
		}
		parenDepth, end := 0, -1
		for i := start + len("var("); i < len(value); i++ {
			switch value[i] {
			case '(':
				parenDepth++
			case ')':
				if parenDepth == 0 {
					end = i
				} else {
					parenDepth--
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return "", false
		}

		contents := value[start+len("var(") : end]
		parts := strings.SplitN(contents, ",", 2)
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		fallback, hasFallback := "", len(parts) == 2
		if hasFallback {
			fallback = strings.TrimSpace(parts[1])
		}

		replacement, found := variables[name]
		valid := found && !resolving[name]
		if valid {
			resolving[name] = true
			replacement, valid = resolveVariablesWithStack(replacement, variables, resolving, depth+1)
			delete(resolving, name)
		}
		if !valid {
			if !hasFallback {
				return "", false
			}
			replacement, valid = resolveVariablesWithStack(fallback, variables, resolving, depth+1)
			if !valid {
				return "", false
			}
		}
		value = value[:start] + replacement + value[end+1:]
	}
}

func indexVar(value string) int {
	for i := 0; i+len("var(") <= len(value); i++ {
		if (value[i] == 'v' || value[i] == 'V') &&
			(value[i+1] == 'a' || value[i+1] == 'A') &&
			(value[i+2] == 'r' || value[i+2] == 'R') && value[i+3] == '(' {
			return i
		}
	}
	return -1
}

func nodeMatchesSelector(node *dom.Node, selector string) bool {
	if node == nil || node.Type != dom.ElementNode {
		return false
	}

	selector = strings.TrimSpace(selector)
	if selector == ":root" {
		return node.Parent != nil && node.Parent.Type == dom.DocumentNode
	}
	if selector == "" {
		return true
	}
	return node.Matches(selector)
}

func applyDeclaration(style *ComputedStyle, prop, val string) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	val = strings.TrimSpace(val)

	switch {
	case prop == "margin" || strings.HasPrefix(prop, "margin-"),
		prop == "padding" || strings.HasPrefix(prop, "padding-"):
		applyBoxModel(style, prop, val)
	case prop == "border" || strings.HasPrefix(prop, "border-"):
		applyBorder(style, prop, val)
	case prop == "width", prop == "height", prop == "min-width", prop == "max-width",
		prop == "gap", prop == "grid-template-columns", prop == "grid-template-rows":
		applyDimensions(style, prop, val)
	case prop == "top", prop == "left", prop == "right", prop == "bottom":
		applyOffset(style, prop, val)
	case prop == "color" || prop == "background-color":
		applyColor(style, prop, val)
	default:
		applyLayout(style, prop, val)
	}
}

// applyBoxModel sets margin and padding properties.
func applyBoxModel(style *ComputedStyle, prop, val string) {
	switch prop {
	case "margin":
		style.Margin = parseBoxModel(val)
	case "margin-top":
		style.Margin.Top = parseLength(val)
	case "margin-right":
		style.Margin.Right = parseLength(val)
	case "margin-bottom":
		style.Margin.Bottom = parseLength(val)
	case "margin-left":
		style.Margin.Left = parseLength(val)
	case "padding":
		style.Padding = parseBoxModel(val)
	case "padding-top":
		style.Padding.Top = parseLength(val)
	case "padding-right":
		style.Padding.Right = parseLength(val)
	case "padding-bottom":
		style.Padding.Bottom = parseLength(val)
	case "padding-left":
		style.Padding.Left = parseLength(val)
	}
}

// applyBorder sets border edge, width, color, style and radius properties.
func applyBorder(style *ComputedStyle, prop, val string) {
	switch prop {
	case "border":
		b := parseBorder(val)
		style.BorderTop = b
		style.BorderRight = b
		style.BorderBottom = b
		style.BorderLeft = b
	case "border-top":
		style.BorderTop = parseBorder(val)
	case "border-right":
		style.BorderRight = parseBorder(val)
	case "border-bottom":
		style.BorderBottom = parseBorder(val)
	case "border-left":
		style.BorderLeft = parseBorder(val)
	case "border-width":
		w := parseBorderWidth(val)
		style.BorderTop.Width = w
		style.BorderRight.Width = w
		style.BorderBottom.Width = w
		style.BorderLeft.Width = w
	case "border-color":
		c := parseColor(val)
		style.BorderTop.Color = c
		style.BorderRight.Color = c
		style.BorderBottom.Color = c
		style.BorderLeft.Color = c
	case "border-style":
		s := parseBorderStyle(val)
		style.BorderTop.Style = s
		style.BorderRight.Style = s
		style.BorderBottom.Style = s
		style.BorderLeft.Style = s
	case "border-radius":
		r := parseLength(val)
		style.BorderRadiusTopLeft = r
		style.BorderRadiusTopRight = r
		style.BorderRadiusBottomRight = r
		style.BorderRadiusBottomLeft = r
	case "border-top-left-radius":
		style.BorderRadiusTopLeft = parseLength(val)
	case "border-top-right-radius":
		style.BorderRadiusTopRight = parseLength(val)
	case "border-bottom-right-radius":
		style.BorderRadiusBottomRight = parseLength(val)
	case "border-bottom-left-radius":
		style.BorderRadiusBottomLeft = parseLength(val)
	}
}

// applyDimensions sets width/height/gap and grid-template properties.
func applyDimensions(style *ComputedStyle, prop, val string) {
	switch prop {
	case "width":
		style.Width = parseLength(val)
	case "height":
		style.Height = parseLength(val)
	case "min-width":
		style.MinWidth = parseLength(val)
	case "max-width":
		style.MaxWidth = parseLength(val)
	case "gap":
		style.Gap = parseLength(val)
	case "grid-template-columns":
		style.GridTemplateColumns = parseLengthList(val)
	case "grid-template-rows":
		style.GridTemplateRows = parseLengthList(val)
	}
}

// applyOffset sets the top/left/right/bottom offset properties.
func applyOffset(style *ComputedStyle, prop, val string) {
	switch prop {
	case "top":
		style.Top = parseLength(val)
	case "left":
		style.Left = parseLength(val)
	case "right":
		style.Right = parseLength(val)
	case "bottom":
		style.Bottom = parseLength(val)
	}
}

// applyColor sets foreground and background colors.
func applyColor(style *ComputedStyle, prop, val string) {
	switch prop {
	case "color":
		style.Color = parseColor(val)
	case "background-color":
		style.BackgroundColor = parseColor(val)
	}
}

// applyLayout sets the remaining layout properties.
func applyLayout(style *ComputedStyle, prop, val string) {
	switch prop {
	case "display":
		style.Display = parseDisplay(val)
	case "position":
		style.Position = parsePosition(val)
	case "overflow":
		style.Overflow = parseOverflow(val)
	case "z-index":
		style.ZIndex = parseInt(val)
	case "text-align":
		style.TextAlign = parseTextAlign(val)
	case "flex-direction":
		style.FlexDirection = parseFlexDirection(val)
	case "justify-content":
		style.JustifyContent = parseJustifyContent(val)
	case "align-items":
		style.AlignItems = parseAlignItems(val)
	case "flex-wrap":
		style.FlexWrap = strings.HasPrefix(strings.TrimSpace(val), "wrap")
	case "order":
		style.Order = parseInt(val)
	case "flex-grow":
		style.FlexGrow = max(0, parseFloat(val))
	case "flex-shrink":
		style.FlexShrink = max(0, parseFloat(val))
	}
}
