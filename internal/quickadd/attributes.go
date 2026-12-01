package quickadd

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/OpenTodoApp/opentodo/internal/textutil"
)

// Project is the slice of a project #name matching needs.
type Project struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived,omitempty"`
	Deleted  bool   `json:"deleted,omitempty"`
	ParentID string `json:"parent_id,omitempty"`
}

// Section is the slice of a section /name matching needs.
type Section struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"project_id"`
	Position  int64  `json:"position,omitempty"`
	CreatedAt int64  `json:"created_at,omitempty"`
	Deleted   bool   `json:"deleted,omitempty"`
}

// MaxEstimateMinutes mirrors the server's bound (one week).
const MaxEstimateMinutes = 10080

var foldSep = regexp.MustCompile(`[\s_-]+`)

func foldName(s string) string { return foldSep.ReplaceAllString(textutil.FoldWord(s), "") }

func depthOf(p Project, byID map[string]Project) int {
	depth := 0
	seen := map[string]bool{p.ID: true}
	cur := p
	for cur.ParentID != "" {
		parent, ok := byID[cur.ParentID]
		if !ok || seen[parent.ID] {
			break
		}
		seen[parent.ID] = true
		depth++
		cur = parent
	}
	return depth
}

func matchProject(token string, projects []Project) *Project {
	if !strings.HasPrefix(token, "#") || len(token) < 2 {
		return nil
	}
	if strings.Contains(token, "/") {
		return matchProjectPath(token, projects)
	}
	want := foldName(token[1:])
	if want == "" {
		return nil
	}
	var live, exact, prefix []Project
	for _, p := range projects {
		if !p.Archived && !p.Deleted {
			live = append(live, p)
		}
	}
	for _, p := range live {
		f := foldName(p.Name)
		if f == want {
			exact = append(exact, p)
		}
		if strings.HasPrefix(f, want) {
			prefix = append(prefix, p)
		}
	}
	if len(exact) == 1 {
		return &exact[0]
	}
	if len(exact) > 1 {
		byID := map[string]Project{}
		for _, p := range live {
			byID[p.ID] = p
		}
		sort.SliceStable(exact, func(i, j int) bool {
			di, dj := depthOf(exact[i], byID), depthOf(exact[j], byID)
			if di != dj {
				return di < dj
			}
			return exact[i].ID < exact[j].ID
		})
		return &exact[0]
	}
	if len(prefix) == 1 {
		return &prefix[0]
	}
	return nil
}

func trimPunct(s string) string { return strings.TrimRight(s, ",;") }

func matchLabel(token string) (string, bool) {
	if !strings.HasPrefix(token, "@") || len(token) < 2 {
		return "", false
	}
	name := trimPunct(token[1:])
	if name == "" || strings.ContainsAny(name, " \t\n") {
		return "", false
	}
	return name, true
}

var priorityRE = regexp.MustCompile(`(?i)^p([1-4])$`)

var energyRE = regexp.MustCompile(`^~([A-Za-z]+)$`)

// matchEnergy reads `~deep`, `~medium`, `~low` or any shorter prefix, any
// case, a trailing comma dropped (OpenSpec change task-energy, D4); ""
// otherwise, so `~6` stays text.
func matchEnergy(token string) string {
	m := energyRE.FindStringSubmatch(trimPunct(token))
	if m == nil {
		return ""
	}
	w := strings.ToLower(m[1])
	for _, e := range []string{"deep", "medium", "low"} {
		if strings.HasPrefix(e, w) {
			return e
		}
	}
	return ""
}

func matchPriority(token string) int {
	if m := priorityRE.FindStringSubmatch(trimPunct(token)); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

var (
	durHRE   = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)h(?:(\d{1,2})(?:m|min)?)?$`)
	durMRE   = regexp.MustCompile(`^(\d+)(m|min|mins|minutes)$`)
	durNumRE = regexp.MustCompile(`^(\d+)$`)
)

// matchDuration mirrors attributes.ts: +30, +30m, +2h, +1h30, 45min, 2h.
func matchDuration(token string, bareHourIsTime bool) int {
	t := strings.ToLower(trimPunct(token))
	plus := strings.HasPrefix(t, "+")
	body := strings.TrimPrefix(t, "+")
	if body == "" {
		return 0
	}
	minutes := -1.0
	if m := durHRE.FindStringSubmatch(body); m != nil {
		hours, _ := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		mins := 0.0
		if m[2] != "" {
			v, _ := strconv.Atoi(m[2])
			mins = float64(v)
		}
		if mins > 59 {
			return 0
		}
		if !plus && (bareHourIsTime || m[2] != "") {
			return 0
		}
		minutes = math.Round(hours*60 + mins)
	} else if m := durMRE.FindStringSubmatch(body); m != nil {
		if !plus && m[2] == "m" {
			return 0
		}
		v, _ := strconv.Atoi(m[1])
		minutes = float64(v)
	} else if m := durNumRE.FindStringSubmatch(body); plus && m != nil {
		v, _ := strconv.Atoi(m[1])
		minutes = float64(v)
	}
	if minutes < 1 || minutes > MaxEstimateMinutes || minutes != math.Trunc(minutes) {
		return 0
	}
	return int(minutes)
}

// spentRE is `<spent>/<estimate>` (OpenSpec change time-tracking, design D10):
// both parts carry a unit (h with optional minutes, or m/min/mins/minutes), so
// a day-month date such as 30/12 never matches, and there is no "+".
var (
	spentPart = `(\d+(?:[.,]\d+)?h(?:\d{1,2}(?:m|min)?)?|\d+(?:m|min|mins|minutes))`
	spentRE   = regexp.MustCompile(`^` + spentPart + `/` + spentPart + `$`)
	spentHRE  = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)h(?:(\d{1,2})(?:m|min)?)?$`)
	spentMRE  = regexp.MustCompile(`^(\d+)(?:m|min|mins|minutes)$`)
)

// spentPartMinutes reads one part of a spent token in minutes (0 when invalid).
func spentPartMinutes(s string) int {
	if m := spentHRE.FindStringSubmatch(s); m != nil {
		hours, _ := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		mins := 0
		if m[2] != "" {
			mins, _ = strconv.Atoi(m[2])
		}
		if mins > 59 {
			return 0
		}
		v := math.Round(hours*60 + float64(mins))
		if v < 1 || v > MaxEstimateMinutes {
			return 0
		}
		return int(v)
	}
	if m := spentMRE.FindStringSubmatch(s); m != nil {
		v, _ := strconv.Atoi(m[1])
		if v < 1 || v > MaxEstimateMinutes {
			return 0
		}
		return v
	}
	return 0
}

// matchSpent mirrors attributes.ts: 30m/2h is 30 minutes already spent and a
// two-hour estimate. ok is false unless both parts are valid durations.
func matchSpent(token string) (spent, estimate int, ok bool) {
	m := spentRE.FindStringSubmatch(strings.ToLower(trimPunct(token)))
	if m == nil {
		return 0, 0, false
	}
	spent, estimate = spentPartMinutes(m[1]), spentPartMinutes(m[2])
	return spent, estimate, spent > 0 && estimate > 0
}

// matchProjectPath resolves a "#Parent/Child" token (smart-title-tokens D2): every
// segment matches a project name exactly (folded) and each is the parent of the next.
// No prefix matching. Mirrors matchProjectPath in web/src/lib/nlp/attributes.ts.
// sectionParts splits /Section or /Project/Section into its project path and
// section name; ok is false for anything else.
func sectionParts(token string) (projectPath, name string, ok bool) {
	if !strings.HasPrefix(token, "/") || len(token) < 2 {
		return "", "", false
	}
	parts := strings.Split(token[1:], "/")
	for _, p := range parts {
		if p == "" {
			return "", "", false
		}
	}
	return strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1], true
}

func liveSections(sections []Section, projects []Project) []Section {
	live := map[string]bool{}
	for _, p := range projects {
		if !p.Archived && !p.Deleted {
			live[p.ID] = true
		}
	}
	out := make([]Section, 0, len(sections))
	for _, s := range sections {
		if !s.Deleted && live[s.ProjectID] {
			out = append(out, s)
		}
	}
	return out
}

func sectionLess(a, b Section) bool {
	if a.Position != b.Position {
		return a.Position < b.Position
	}
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt < b.CreatedAt
	}
	return a.ID < b.ID
}

func pickSection(candidates []Section, want string, oneProject bool) *Section {
	var exact, prefix []Section
	for _, s := range candidates {
		f := foldName(s.Name)
		if f == want {
			exact = append(exact, s)
		}
		if strings.HasPrefix(f, want) {
			prefix = append(prefix, s)
		}
	}
	if len(exact) == 1 {
		return &exact[0]
	}
	if len(exact) > 1 {
		if !oneProject {
			return nil
		}
		sort.SliceStable(exact, func(i, j int) bool { return sectionLess(exact[i], exact[j]) })
		return &exact[0]
	}
	if len(prefix) == 1 {
		return &prefix[0]
	}
	return nil
}

// MatchSection resolves /Section or /Project/Section against the live sections
// of the projects the field offers. A bare token resolves only in currentProjectID
// when given; otherwise only when one live section in the account matches.
// Mirrors matchSection in web/src/lib/nlp/attributes.ts.
func MatchSection(token string, sections []Section, projects []Project, currentProjectID string) *Section {
	projectPath, name, ok := sectionParts(token)
	if !ok {
		return nil
	}
	want := foldName(name)
	if want == "" {
		return nil
	}
	live := liveSections(sections, projects)
	if projectPath != "" {
		project := matchProject("#"+projectPath, projects)
		if project == nil {
			return nil
		}
		var in []Section
		for _, s := range live {
			if s.ProjectID == project.ID {
				in = append(in, s)
			}
		}
		return pickSection(in, want, true)
	}
	if currentProjectID != "" {
		var in []Section
		for _, s := range live {
			if s.ProjectID == currentProjectID {
				in = append(in, s)
			}
		}
		return pickSection(in, want, true)
	}
	return pickSection(live, want, false)
}

// SectionMiss says why a /token names no section: ambiguous (with the count) or
// none. ok is false for a path whose project does not resolve, so ordinary paths
// stay silent. Mirrors sectionMiss in web/src/lib/nlp/attributes.ts.
func SectionMiss(token string, sections []Section, projects []Project, currentProjectID string) (ambiguous bool, count int, ok bool) {
	projectPath, name, valid := sectionParts(token)
	if !valid {
		return false, 0, false
	}
	want := foldName(name)
	if want == "" || MatchSection(token, sections, projects, currentProjectID) != nil {
		return false, 0, false
	}
	var candidates []Section
	if projectPath != "" {
		project := matchProject("#"+projectPath, projects)
		if project == nil {
			return false, 0, false
		}
		for _, s := range liveSections(sections, projects) {
			if s.ProjectID == project.ID {
				candidates = append(candidates, s)
			}
		}
	} else {
		candidates = liveSections(sections, projects)
		if currentProjectID != "" {
			var in []Section
			for _, s := range candidates {
				if s.ProjectID == currentProjectID {
					in = append(in, s)
				}
			}
			candidates = in
		}
	}
	for _, s := range candidates {
		if strings.HasPrefix(foldName(s.Name), want) {
			count++
		}
	}
	return count > 1, count, true
}

func matchProjectPath(token string, projects []Project) *Project {
	raw := strings.Split(token[1:], "/")
	parts := make([]string, len(raw))
	for i, r := range raw {
		parts[i] = foldName(r)
		if parts[i] == "" {
			return nil
		}
	}
	if len(parts) < 2 {
		return nil
	}
	byID := map[string]Project{}
	var live []Project
	for _, p := range projects {
		if !p.Archived && !p.Deleted {
			live = append(live, p)
			byID[p.ID] = p
		}
	}
	fits := func(p Project) bool {
		cur, ok := p, true
		for i, part := range slices.Backward(parts) {
			if !ok || foldName(cur.Name) != part {
				return false
			}
			if i > 0 {
				cur, ok = byID[cur.ParentID]
			}
		}
		return true
	}
	var found []Project
	for _, p := range live {
		if fits(p) {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		return nil
	}
	sort.SliceStable(found, func(i, j int) bool {
		di, dj := depthOf(found[i], byID), depthOf(found[j], byID)
		if di != dj {
			return di < dj
		}
		return found[i].ID < found[j].ID
	})
	return &found[0]
}
