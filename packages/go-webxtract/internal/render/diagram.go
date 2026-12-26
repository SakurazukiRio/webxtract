package render

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

type diagramRecord struct {
	source  string
	diagram string
}

var diagramAllowedTags = map[string]bool{
	"svg": true, "g": true, "circle": true, "ellipse": true, "line": true,
	"path": true, "polygon": true, "polyline": true, "rect": true, "text": true,
	"tspan": true, "title": true, "desc": true,
}

var diagramShapeTags = map[string]bool{
	"circle": true, "rect": true, "line": true, "path": true,
	"polygon": true, "ellipse": true, "polyline": true,
}

var diagramGeomAttrs = map[string]bool{
	"x": true, "y": true, "x1": true, "x2": true, "y1": true, "y2": true,
	"cx": true, "cy": true, "r": true, "rx": true, "ry": true, "dx": true, "dy": true,
	"width": true, "height": true, "viewbox": true, "stroke-width": true,
	"stroke-dasharray": true, "opacity": true, "fill-opacity": true,
	"stroke-opacity": true, "font-size": true, "points": true,
}

var diagramPalette = map[string]string{
	"slate": "94a3b864748b475569", "gray": "9ca3af6b72804b5563",
	"zinc": "a1a1aa71717a52525b", "neutral": "a3a3a3737373525252",
	"stone": "a8a29e78716c57534e", "red": "f87171ef4444dc2626",
	"orange": "fb923cf97316ea580c", "amber": "fbbf24f59e0bd97706",
	"yellow": "facc15eab308ca8a04", "lime": "a3e63584cc1665a30d",
	"green": "4ade8022c55e16a34a", "emerald": "34d39910b981059669",
	"teal": "2dd4bf14b8a60d9488", "cyan": "22d3ee06b6d40891b2",
	"sky": "38bdf80ea5e90284c7", "blue": "60a5fa3b82f62563eb",
	"indigo": "818cf86366f14f46e5", "violet": "a78bfa8b5cf67c3aed",
	"purple": "c084fca855f79333ea", "fuchsia": "e879f9d946efc026d3",
	"pink": "f472b6ec4899db2777", "rose": "fb7185f43f5ee11d48",
}

var diagramFontWeights = map[string]string{
	"normal": "400", "medium": "500", "semibold": "600",
	"bold": "700", "extrabold": "800", "black": "900",
}

var (
	diagBasicPaintRe = regexp.MustCompile(`^(?:none|white|black|transparent)$`)
	diagShadeRe      = regexp.MustCompile(`^(?:color-)?([a-z]+)-([456])00$`)
	diagGeomValRe    = regexp.MustCompile(`^[-+.,\d%\seE]+$`)
	diagAspectRe     = regexp.MustCompile(`^(?:none|x(?:Min|Mid|Max)Y(?:Min|Mid|Max)(?: (?:meet|slice))?)$`)
	diagPathRe       = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZzEe\d ,.+-]+$`)
	diagColorValRe   = regexp.MustCompile(`(?i)^(?:#[0-9a-f]{3,8}|[a-z]+)$`)
	diagTransformRe  = regexp.MustCompile(`^(?:(?:translate|scale|rotate|matrix|skewX|skewY)\([-+.,\d\seE]+\)\s*)+$`)
	diagAnchorRe     = regexp.MustCompile(`^[a-z-]+$`)
	diagGridLineRe   = regexp.MustCompile(`(?i)\bgrid-?line\b`)
	diagTextSizeRe   = regexp.MustCompile(`(?:^|\s)text-\[(\d{1,2})px\](?:\s|$)`)
	diagFontWeightRe = regexp.MustCompile(`(?:^|\s)font-([a-z]+)(?:\s|$)`)
	diagPaintClsRe   = regexp.MustCompile(`^(fill|stroke)-([a-z]+(?:-\d+)?)$`)
	diagSkipPaintRe  = regexp.MustCompile(`^(?:opacity|width|linecap|linejoin|dash|rule)\b`)
	diagPathAreaRe   = regexp.MustCompile(`\b(?:path-area|area-path)\b`)
	diagPathLineRe   = regexp.MustCompile(`\b(?:path-line|line-path)\b`)
	diagVarRe        = regexp.MustCompile(`^(?:light-dark\(\s*)?var\(--([\w-]+)\)`)
)

func diagPaint(name, fallback string) string {
	if diagBasicPaintRe.MatchString(name) {
		return name
	}
	if strings.HasPrefix(name, "background-color") {
		return "Canvas"
	}
	if m := diagShadeRe.FindStringSubmatch(name); m != nil {
		if shades, ok := diagramPalette[m[1]]; ok {
			lvl, _ := strconv.Atoi(m[2])
			off := (lvl - 4) * 6
			if off >= 0 && off+6 <= len(shades) {
				return "#" + shades[off:off+6]
			}
		}
	}
	return fallback
}

func diagAttrAllowed(k, v string) bool {
	if diagramGeomAttrs[k] {
		return len(v) <= 220 && diagGeomValRe.MatchString(v)
	}
	switch k {
	case "preserveaspectratio":
		return diagAspectRe.MatchString(v)
	case "d":
		return len(v) <= 12000 && diagPathRe.MatchString(v)
	case "fill", "stroke":
		return diagColorValRe.MatchString(v)
	case "transform":
		return diagTransformRe.MatchString(v)
	case "text-anchor", "dominant-baseline":
		return diagAnchorRe.MatchString(v)
	case "xmlns":
		return v == "http://www.w3.org/2000/svg"
	}
	return false
}

func diagAccessibleName(label string) string {
	safe := NormWS(label)
	safe = strings.ReplaceAll(safe, "&", "&amp;")
	safe = strings.ReplaceAll(safe, `"`, "&quot;")
	safe = strings.ReplaceAll(safe, "<", "&lt;")
	safe = strings.ReplaceAll(safe, ">", "&gt;")
	return ` role="img" aria-label="` + safe + `"`
}

func diagEscapeText(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}

// staticDiagram 对齐上游 src/document-diagram.js：
// 重建精简、无外链/脚本/动画/事件的静态 SVG 图表，保障清洗 HTML 输出安全。
func staticDiagram(root *dom.Node) *diagramRecord {
	if root == nil || root.Attrs["viewbox"] == "" {
		return nil
	}
	parentRole := ""
	if root.Parent != nil {
		parentRole = root.Parent.Attrs["role"]
	}
	if root.Attrs["aria-hidden"] == "true" && parentRole != "img" &&
		!(root.Attrs["width"] == "100%" && root.Attrs["height"] == "100%" && NormWS(nodeText(root)) != "") {
		return nil
	}

	count := 0
	shape := false
	invalid := false

	var build func(n *dom.Node, depth int) string
	build = func(n *dom.Node, depth int) string {
		count++
		if count > 160 || depth > 12 {
			invalid = true
			return ""
		}
		if !diagramAllowedTags[n.Tag] || (depth > 0 && n.Tag == "svg") {
			invalid = true
			return ""
		}
		if diagramShapeTags[n.Tag] {
			shape = true
		}
		var tag strings.Builder
		tag.WriteByte('<')
		tag.WriteString(n.Tag)

		classes := n.Attrs["class"]
		if n.Tag == "line" && diagGridLineRe.MatchString(classes) && n.Attrs["stroke"] == "" {
			if n.Attrs["stroke-opacity"] == "" {
				tag.WriteString(` stroke-opacity="0.2"`)
			}
			tag.WriteString(` stroke="currentColor"`)
		}
		if n.Tag == "text" || n.Tag == "tspan" {
			var size string
			if n.Attrs["font-size"] == "" {
				if m := diagTextSizeRe.FindStringSubmatch(classes); m != nil {
					size = m[1]
				}
			}
			var weight string
			if m := diagFontWeightRe.FindStringSubmatch(classes); m != nil {
				weight = diagramFontWeights[m[1]]
			}
			if weight != "" {
				tag.WriteString(` style="`)
				if size != "" {
					tag.WriteString("font-size:" + size + "px;")
				}
				tag.WriteString("font-weight:" + weight + `"`)
			} else if size != "" {
				tag.WriteString(` font-size="` + size + `"`)
			}
		}
		for _, tok := range strings.Fields(classes) {
			m := diagPaintClsRe.FindStringSubmatch(tok)
			if m == nil {
				continue
			}
			key, name := m[1], m[2]
			if n.Attrs[key] != "" || strings.Contains(tag.String(), " "+key+"=") || diagSkipPaintRe.MatchString(name) {
				continue
			}
			tag.WriteString(" " + key + `="` + diagPaint(name, "currentColor") + `"`)
		}
		isArea := n.Tag == "path" && diagPathAreaRe.MatchString(classes)
		if n.Tag == "path" && n.Attrs["fill"] == "" && !strings.Contains(tag.String(), " fill=") &&
			(isArea || diagPathLineRe.MatchString(classes)) {
			if !isArea && n.Attrs["stroke"] == "" && !strings.Contains(tag.String(), " stroke=") {
				tag.WriteString(` stroke="currentColor"`)
			}
			tag.WriteString(` fill="none"`)
		}
		for key, raw := range n.Attrs {
			value := strings.TrimSpace(raw)
			if key == "fill" || key == "stroke" {
				if vm := diagVarRe.FindStringSubmatch(value); vm != nil {
					fb := "currentColor"
					if key == "fill" && n.Tag != "text" {
						fb = "none"
					}
					value = diagPaint(vm[1], fb)
				}
			}
			if diagAttrAllowed(key, value) || (depth == 0 && key == "aria-hidden" && value == "true" && n.Attrs["aria-label"] == "") {
				attrName := key
				if key == "viewbox" {
					attrName = "viewBox"
				} else if key == "preserveaspectratio" {
					attrName = "preserveAspectRatio"
				}
				tag.WriteString(" " + attrName + `="` + value + `"`)
			}
		}
		cur := tag.String()
		if !isArea && (n.Tag == "path" || n.Tag == "line") && !strings.Contains(cur, " stroke=") &&
			(!strings.Contains(cur, " fill=") || strings.Contains(cur, ` fill="none"`)) {
			tag.WriteString(` stroke="currentColor"`)
		}
		if depth == 0 && n.Attrs["aria-label"] != "" {
			tag.WriteString(diagAccessibleName(n.Attrs["aria-label"]))
		}

		var children strings.Builder
		for _, ch := range n.Children {
			if ch.Node == nil {
				if strings.TrimSpace(ch.Text) != "" {
					count++
					if count > 160 || depth+1 > 12 {
						invalid = true
						break
					}
					children.WriteString(diagEscapeText(NormWS(ch.Text)))
				}
			} else {
				children.WriteString(build(ch.Node, depth+1))
			}
		}
		end := "</" + n.Tag + ">"
		if diagramShapeTags[n.Tag] {
			return tag.String() + ">" + end + children.String()
		}
		return tag.String() + ">" + children.String() + end
	}

	svg := build(root, 0)
	raw := svg
	if last := strings.LastIndex(svg, "</text>"); last >= 0 {
		raw = strings.ReplaceAll(svg[:last], "</text>", "</text> ") + svg[last:]
	}
	if !shape || invalid || len(raw) >= 16000 {
		return nil
	}
	var wrapLabel string
	if root.Parent != nil && root.Parent.Attrs["role"] == "img" {
		wrapLabel = root.Parent.Attrs["aria-label"]
	}
	if NormWS(nodeText(root)) == "" && root.Attrs["aria-label"] == "" && wrapLabel == "" {
		return nil
	}
	diagram := raw
	if root.Attrs["aria-label"] == "" {
		if root.Attrs["aria-hidden"] == "true" {
			diagram = strings.Replace(diagram, ` aria-hidden="true"`, "", 1)
		}
		if wrapLabel != "" {
			diagram = "<svg" + diagAccessibleName(wrapLabel) + diagram[4:]
		}
	}
	if len(diagram) >= 16000 {
		return nil
	}
	return &diagramRecord{source: raw, diagram: diagram}
}
