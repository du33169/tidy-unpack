package ui

import (
	"gioui.org/layout"
	"gioui.org/text"

	"tidyunpack/internal/config"
)

// The "Rules" page: the auto extraction rule and the per-content-type actions.

var ruleChoices = []struct {
	r           config.Rule
	label, desc string
}{
	{config.RuleDefault, M("Default"), M("Pick the tidiest result for each kind of content")},
	{config.RuleParent, M("Create parent folder"), M("Always put the content into a new folder named after the archive")},
	{config.RuleHere, M("Extract here"), M("Put the content straight into the destination as it is, without a parent folder")},
	{config.RuleAsk, M("Ask every time"), M("Show the content tree every time and choose which levels to keep")},
	{config.RulePerType, M("Set per type"), M("Configure the four content types below")},
}

func ruleDesc(r string) string {
	for _, c := range ruleChoices {
		if string(c.r) == r {
			return T(c.desc)
		}
	}
	return ""
}

// withExample appends "· Example: …" to a description, on the same line.
func withExample(desc, example string) string {
	if example == "" {
		return desc
	}
	return desc + "  ·  " + T("Example: {{.Example}}", "Example", example)
}

// shapeDesc is the description of action a for a content type, with the result for x.zip.
func shapeDesc(shape config.Shape, a config.Action) string {
	d := config.ActionDesc(shape, a)
	if d == "" {
		return ""
	}
	return withExample(T(d), config.ActionResult(shape, a))
}

var shapeInfo = []struct {
	s     config.Shape
	title string
}{
	{config.ShapeSingleFile, M("Content is a single file")},
	{config.ShapeSingleDir, M("Content is a single folder")},
	{config.ShapeNested, M("Content is a chain of nested folders")},
	{config.ShapeMultiple, M("Content is multiple files or folders")},
}

// updateExtraction handles the rules page and reports whether the
// settings were changed.
func (s *settings) updateExtraction(gtx C) (changed bool) {
	c := s.st.cfg
	if s.rule.Update(gtx) {
		c.Rule.Global = config.Rule(s.rule.Value)
		changed = true
	}
	for i, si := range shapeInfo {
		if s.shapes[i].Update(gtx) {
			*c.ShapeAction(si.s) = config.Action(s.shapes[i].Value)
			changed = true
		}
	}
	return changed
}

// extractionCard: the auto extraction rule and the per-content-type actions.
// The per-type part is introduced by a divider with a centered label, so it
// reads as a section of the card rather than another option.
func (s *settings) extractionCard(gtx C, th *Theme) D {
	custom := s.rule.Value == string(config.RulePerType)
	return Card(gtx, func(gtx C) D {
		segs := make([]segment, len(ruleChoices))
		for i, r := range ruleChoices {
			segs[i] = segment{string(r.r), T(r.label)}
		}
		desc := T("Used when the auto extraction rule is \"Set per type\".")
		if !custom {
			desc = T("Decided by the current rule; the effective choice is shown.")
		}
		children := []layout.FlexChild{ // no heading: the page title says it
			layout.Rigid(func(gtx C) D {
				return th.SegmentedRow(gtx, th.Subheading(T("Auto extraction rule")).Layout,
					&s.rule, segs, ruleDesc(s.rule.Value))
			}),
			vgap(20),
			layout.Rigid(func(gtx C) D { return labeledDivider(gtx, th, T("Per content type")) }),
			vgap(4),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				l := th.Small(desc)
				l.Alignment = text.Middle
				return l.Layout(gtx)
			}),
		}
		for i, si := range shapeInfo {
			children = append(children, vgap(14), layout.Rigid(func(gtx C) D {
				return s.shapeGroup(gtx, th, i, si.s, T(si.title), "x.zip → "+config.ShapeSample(si.s), custom)
			}))
		}
		return col(gtx, children...)
	})
}

func (s *settings) shapeGroup(gtx C, th *Theme, i int, shape config.Shape, title, hint string, custom bool) D {
	enum := &s.shapes[i]
	if !custom {
		// show the effective action, read-only
		enum = &s.shown[i]
		enum.Value = string(s.st.cfg.Resolve(s.st.cfg.Rule.Global, shape))
		gtx = gtx.Disabled()
	}
	actions := config.ActionsFor(shape)
	segs := make([]segment, len(actions))
	for i, a := range actions {
		segs[i] = segment{string(a), T(config.ActionLabel(a))}
	}
	desc := shapeDesc(shape, config.Action(enum.Value))
	heading := func(gtx C) D {
		return row(gtx,
			layout.Rigid(th.Body(title).Layout),
			hgap(8),
			layout.Rigid(th.Small(hint).Layout),
		)
	}
	return th.SegmentedRow(gtx, heading, enum, segs, desc)
}
