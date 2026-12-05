package contextitems

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// The rules that say what extraction finds are data: rules.json in this
// package holds the defaults, and a user's context_rules.json is laid over
// them (LayerJSON). A rule names the kind it produces, a matcher from the
// finite set below, a pattern, the capture group that is the value, and an
// optional normalizer and canonical-key strategy from finite sets.
//
// Matchers (Rule.Matcher):
//
//   - regex: the pattern's group is the value.
//   - url: as regex, then the value must parse as a URL with a host.
//   - path: as regex, then the value must look like a file path: not glued
//     onto a word (an @path is allowed), and either an explicit prefix
//     (/, ~/, ./, ../), a slash path with an extension, a known basename or
//     a :line, or a bare name with a known extension. Lists: extensions,
//     basenames, branchPrefixes (slash paths under these are branch names
//     unless they have a known extension). The value's :line[:col] fills
//     the item's Line and Col.
//   - dirExists: as regex, then the value (~ expanded, relative values
//     joined to Options.BaseDir) must be a directory (Options.Stat).
//   - osc8: OSC-8 terminal hyperlinks; the pattern, when set, filters URIs.
//   - codeFence: Markdown fenced code blocks.
//   - codeInline: Markdown inline code spans.
//
// Normalizers (Rule.Normalize): trimURL (trailing punctuation and
// unbalanced closing brackets), trimPath (trailing punctuation and
// closers), trimSlash (trailing "/"), lower, collapseSpace (runs of white
// space to one space). Every value is also trimmed of white space.
//
// Canonical keys (Rule.Canon), which make one record per value: value
// (default: kind + value), uri (one key for every rule that sees the same
// URI, whatever its kind), path (kind + the path without :line:col), hash
// (a short SHA-256 of the normalized text, for code).
//
// Line rules (regex, url, path, dirExists) run in order on each line; a
// rule's match is skipped where it overlaps one an earlier rule took,
// unless the rule sets overlap (it then neither blocks nor is blocked).

// Matchers, normalizers and canonical-key strategies (see above).
const (
	MatcherRegex      = "regex"
	MatcherURL        = "url"
	MatcherPath       = "path"
	MatcherDirExists  = "dirExists"
	MatcherOSC8       = "osc8"
	MatcherCodeFence  = "codeFence"
	MatcherCodeInline = "codeInline"

	NormalizeTrimURL       = "trimURL"
	NormalizeTrimPath      = "trimPath"
	NormalizeTrimSlash     = "trimSlash"
	NormalizeLower         = "lower"
	NormalizeCollapseSpace = "collapseSpace"

	CanonValue = "value"
	CanonURI   = "uri"
	CanonPath  = "path"
	CanonHash  = "hash"
)

// Matchers lists every matcher a rule may name.
var Matchers = []string{MatcherRegex, MatcherURL, MatcherPath, MatcherDirExists, MatcherOSC8, MatcherCodeFence, MatcherCodeInline}

// Normalizers lists every normalizer a rule may name.
var Normalizers = []string{NormalizeTrimURL, NormalizeTrimPath, NormalizeTrimSlash, NormalizeLower, NormalizeCollapseSpace}

// Canons lists every canonical-key strategy a rule may name.
var Canons = []string{CanonValue, CanonURI, CanonPath, CanonHash}

// lineMatchers are the matchers that run on each line.
var lineMatchers = []string{MatcherRegex, MatcherURL, MatcherPath, MatcherDirExists}

// Rule is one extraction rule (a row of rules.json or context_rules.json).
type Rule struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	Matcher     string              `json:"matcher"`
	Pattern     string              `json:"pattern,omitempty"`
	Group       int                 `json:"group,omitempty"`
	Normalize   string              `json:"normalize,omitempty"`
	Canon       string              `json:"canon,omitempty"`
	Reject      []string            `json:"reject,omitempty"`
	Lists       map[string][]string `json:"lists,omitempty"`
	Overlap     bool                `json:"overlap,omitempty"`
	Enabled     *bool               `json:"enabled,omitempty"`
	Before      string              `json:"before,omitempty"`
	Description string              `json:"description,omitempty"`
	Example     *RuleExample        `json:"example,omitempty"`
}

// RuleExample is a text a rule finds values in: a structural test runs every
// rule's example through the whole rule set and expects each Want value with
// the rule's kind.
type RuleExample struct {
	Text string   `json:"text"`
	Want []string `json:"want"`
}

// RuleFile is the shape of rules.json and context_rules.json. Vars fill
// {{name}} placeholders in patterns; Kinds say how an item of each kind
// opens (kinds.go).
type RuleFile struct {
	Vars  map[string]string   `json:"vars,omitempty"`
	Kinds map[string]KindSpec `json:"kinds,omitempty"`
	Rules []Rule              `json:"rules"`
}

// IsEnabled reports whether the rule runs (Enabled unset means on).
func (r Rule) IsEnabled() bool { return r.Enabled == nil || *r.Enabled }

//go:embed rules.json
var defaultRulesJSON []byte

// DefaultJSON is the bundled rules.json.
func DefaultJSON() []byte { return slices.Clone(defaultRulesJSON) }

// DefaultRuleFile is the bundled rule file.
func DefaultRuleFile() RuleFile {
	var f RuleFile
	if err := decodeRuleFile(defaultRulesJSON, &f); err != nil {
		panic("contextitems: rules.json: " + err.Error())
	}
	return f
}

var defaultRuleset = sync.OnceValue(func() *Ruleset {
	rs, err := Compile(DefaultRuleFile())
	if err != nil {
		panic("contextitems: rules.json: " + err.Error())
	}
	return rs
})

// Default is the compiled bundled rule set.
func Default() *Ruleset { return defaultRuleset() }

func decodeRuleFile(raw []byte, f *RuleFile) error {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '[' {
		return strictDecode(raw, &f.Rules) // a bare list of rules is a file too
	}
	return strictDecode(raw, f)
}

func strictDecode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// LayerJSON lays a user rule file over base: a rule whose id is in base
// replaces that row (in place, or at its before position), a new id goes
// before the rule its before names or at the end, and vars are merged.
func LayerJSON(base RuleFile, raw []byte) (RuleFile, error) {
	var user RuleFile
	if err := decodeRuleFile(raw, &user); err != nil {
		return base, err
	}
	return Layer(base, user), nil
}

// Layer lays user over base (see LayerJSON).
func Layer(base, user RuleFile) RuleFile {
	out := RuleFile{Vars: map[string]string{}, Rules: slices.Clone(base.Rules)}
	for k, v := range base.Vars {
		out.Vars[k] = v
	}
	for k, v := range user.Vars {
		out.Vars[k] = v
	}
	out.Kinds = layerKinds(base.Kinds, user.Kinds)
	for _, r := range user.Rules {
		if i := slices.IndexFunc(out.Rules, func(o Rule) bool { return o.ID == r.ID }); i >= 0 {
			if r.Before == "" {
				out.Rules[i] = r
				continue
			}
			out.Rules = slices.Delete(out.Rules, i, i+1)
		}
		at := len(out.Rules)
		if r.Before != "" {
			if j := slices.IndexFunc(out.Rules, func(o Rule) bool { return o.ID == r.Before }); j >= 0 {
				at = j
			}
		}
		out.Rules = slices.Insert(out.Rules, at, r)
	}
	return out
}

// Ruleset is a compiled rule file.
type Ruleset struct {
	rules []compiledRule
	file  RuleFile
}

type compiledRule struct {
	Rule
	re     *regexp.Regexp
	reject []*regexp.Regexp
	lists  map[string]map[string]bool
}

var varRe = regexp.MustCompile(`\{\{([A-Za-z0-9_]+)\}\}`)

// Compile compiles a rule file. A rule that does not compile is left out
// and named in the returned error; the others still run.
func Compile(f RuleFile) (*Ruleset, error) {
	rs := &Ruleset{file: f}
	var errs []error
	seen := map[string]bool{}
	for _, r := range f.Rules {
		if seen[r.ID] {
			errs = append(errs, fmt.Errorf("rule %q: duplicate id", r.ID))
			continue
		}
		seen[r.ID] = true
		c, err := compileRule(r, f.Vars)
		if err != nil {
			errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
			continue
		}
		rs.rules = append(rs.rules, c)
	}
	return rs, errors.Join(errs...)
}

func compileRule(r Rule, vars map[string]string) (compiledRule, error) {
	c := compiledRule{Rule: r, lists: map[string]map[string]bool{}}
	switch {
	case strings.TrimSpace(r.ID) == "":
		return c, errors.New("id is empty")
	case strings.TrimSpace(r.Kind) == "":
		return c, errors.New("kind is empty")
	case !slices.Contains(Matchers, r.Matcher):
		return c, fmt.Errorf("matcher %q is not one of %s", r.Matcher, strings.Join(Matchers, ", "))
	case r.Normalize != "" && !slices.Contains(Normalizers, r.Normalize):
		return c, fmt.Errorf("normalize %q is not one of %s", r.Normalize, strings.Join(Normalizers, ", "))
	case r.Canon != "" && !slices.Contains(Canons, r.Canon):
		return c, fmt.Errorf("canon %q is not one of %s", r.Canon, strings.Join(Canons, ", "))
	case r.Pattern == "" && slices.Contains(lineMatchers, r.Matcher):
		return c, fmt.Errorf("matcher %s needs a pattern", r.Matcher)
	}
	if r.Pattern != "" {
		pat := varRe.ReplaceAllStringFunc(r.Pattern, func(m string) string {
			return vars[varRe.FindStringSubmatch(m)[1]]
		})
		re, err := regexp.Compile(pat)
		if err != nil {
			return c, err
		}
		if r.Group < 0 || r.Group > re.NumSubexp() {
			return c, fmt.Errorf("group %d: the pattern has %d groups", r.Group, re.NumSubexp())
		}
		c.re = re
	}
	for _, p := range r.Reject {
		re, err := regexp.Compile(p)
		if err != nil {
			return c, fmt.Errorf("reject %q: %w", p, err)
		}
		c.reject = append(c.reject, re)
	}
	for name, vals := range r.Lists {
		set := map[string]bool{}
		for _, v := range vals {
			set[strings.ToLower(v)] = true
		}
		c.lists[name] = set
	}
	return c, nil
}

// File is the rule file the set was compiled from.
func (rs *Ruleset) File() RuleFile { return rs.file }

// Rules lists the compiled rules in order (enabled or not).
func (rs *Ruleset) Rules() []Rule {
	out := make([]Rule, len(rs.rules))
	for i, c := range rs.rules {
		out[i] = c.Rule
	}
	return out
}

// Kinds lists the kinds the enabled rules produce and the kinds the file
// gives a row (kinds.go), sorted.
func (rs *Ruleset) Kinds() []string {
	var out []string
	for _, c := range rs.rules {
		if c.IsEnabled() && !slices.Contains(out, c.Kind) {
			out = append(out, c.Kind)
		}
	}
	for k := range rs.file.Kinds {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// enabled lists the enabled rules with matcher m, in order.
func (rs *Ruleset) enabled(matchers ...string) []*compiledRule {
	var out []*compiledRule
	for i := range rs.rules {
		c := &rs.rules[i]
		if c.IsEnabled() && slices.Contains(matchers, c.Matcher) {
			out = append(out, c)
		}
	}
	return out
}

// CanonKey is value's canonical key as the rule of kind that finds it keys
// it: the first enabled rule of kind whose pattern finds exactly value (a
// rule with no pattern finds any), else the first rule of kind, else the
// value strategy (a kind no rule produces).
func (rs *Ruleset) CanonKey(kind, value string) string {
	strategy, found := CanonValue, false
	for i := range rs.rules {
		c := &rs.rules[i]
		if !c.IsEnabled() || c.Kind != kind {
			continue
		}
		if c.findsExactly(value) {
			return canonKey(c.Canon, kind, value)
		}
		if !found {
			strategy, found = c.Canon, true
		}
	}
	return canonKey(strategy, kind, value)
}

// findsExactly reports whether the rule's pattern finds value itself (a
// rule with no pattern finds any value).
func (c *compiledRule) findsExactly(value string) bool {
	if c.re == nil {
		return true
	}
	value = strings.TrimSpace(value)
	for _, idx := range c.re.FindAllStringSubmatchIndex(value, -1) {
		if start, end := idx[2*c.Group], idx[2*c.Group+1]; start >= 0 && c.normalize(value[start:end]) == value {
			return true
		}
	}
	return false
}

// normalize applies the rule's normalizer (and always trims white space).
func (c *compiledRule) normalize(v string) string {
	switch c.Normalize {
	case NormalizeTrimURL:
		v = trimURLTrailing(v)
	case NormalizeTrimPath:
		v = trimPathTrailing(v)
	case NormalizeTrimSlash:
		v = strings.TrimRight(v, "/")
	case NormalizeLower:
		v = strings.ToLower(v)
	case NormalizeCollapseSpace:
		v = strings.Join(strings.Fields(v), " ")
	}
	return strings.TrimSpace(v)
}

// rejected reports whether a reject pattern matches value.
func (c *compiledRule) rejected(value string) bool {
	for _, re := range c.reject {
		if re.MatchString(value) {
			return true
		}
	}
	return false
}

// listed reports whether name is in the rule's list (case-insensitive).
func (c *compiledRule) listed(list, name string) bool {
	return c.lists[list][strings.ToLower(name)]
}
