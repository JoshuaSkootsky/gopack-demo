// Package dockerfile parses Dockerfiles into a stage-oriented syntax tree.
//
// The parser is deliberately permissive about instruction semantics: it knows
// the lexical rules (continuations, comments, parser directives, JSON form and
// leading --flags) and stage structure (FROM ... AS name), but leaves argument
// validation and execution semantics to the build package.
package dockerfile

import (
	"encoding/json"
	"fmt"
	"strings"
)

// File is a parsed Dockerfile.
type File struct {
	// Escape is the line continuation character (default '\').
	Escape byte
	// GlobalArgs holds ARG instructions appearing before the first FROM.
	GlobalArgs []Instruction
	// Stages holds the build stages in declaration order.
	Stages []Stage
}

// Stage is one FROM ... AS name block.
type Stage struct {
	// Index is the zero-based position of the stage in the file.
	Index int
	// Name is the stage name as written, or "" if the stage is unnamed.
	Name string
	// Base is the FROM reference (an image, "scratch", or an earlier stage).
	Base string
	// Platform is the value of --platform, if any.
	Platform string
	// FromLine is the 1-based physical line of the FROM instruction.
	FromLine int
	// Instructions holds every instruction after FROM in this stage.
	Instructions []Instruction
}

// Instruction is one logical Dockerfile instruction.
type Instruction struct {
	// Keyword is the upper-cased instruction name (FROM, RUN, COPY, ...).
	Keyword string
	// Args is the raw argument text after the keyword and any leading flags.
	Args string
	// Flags holds leading --name[=value] flags for flag-bearing instructions.
	Flags []Flag
	// JSON is the decoded exec-form argument vector, or nil when the
	// instruction is in shell form.
	JSON []string
	// Line is the 1-based physical line where the instruction starts.
	Line int
}

// Flag is a leading --name[=value] instruction flag.
type Flag struct {
	Name  string
	Value string
}

// Parse parses a Dockerfile.
func Parse(src string) (*File, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	raw := strings.Split(src, "\n")
	esc, first := parseDirectives(raw)
	body := strings.Join(raw[first:], "\n")

	f := &File{Escape: esc}
	seenStage := map[string]int{}

	for _, ll := range scanLogicalLines(body, esc) {
		text := strings.TrimLeft(ll.text, " \t")
		if text == "" {
			continue
		}
		kw, rest := splitKeyword(text)
		inst := Instruction{
			Keyword: strings.ToUpper(kw),
			Line:    ll.line + first,
		}
		rest = strings.TrimSpace(rest)
		if supportsFlags(inst.Keyword) {
			inst.Flags, rest = parseFlags(rest)
		}
		inst.Args = rest
		if supportsJSON(inst.Keyword) && strings.HasPrefix(rest, "[") {
			var argv []string
			if err := json.Unmarshal([]byte(rest), &argv); err == nil {
				inst.JSON = argv
			}
		}

		if inst.Keyword == "FROM" {
			stage, err := parseFrom(inst)
			if err != nil {
				return nil, err
			}
			if stage.Name != "" {
				key := strings.ToLower(stage.Name)
				if prev, dup := seenStage[key]; dup {
					return nil, fmt.Errorf("line %d: duplicate stage name %q (first declared at stage %d)", inst.Line, stage.Name, prev)
				}
				seenStage[key] = len(f.Stages)
			}
			stage.Index = len(f.Stages)
			f.Stages = append(f.Stages, *stage)
			continue
		}

		if len(f.Stages) == 0 {
			// ARG is the only instruction Docker allows before the first FROM.
			if inst.Keyword == "ARG" {
				f.GlobalArgs = append(f.GlobalArgs, inst)
				continue
			}
			return nil, fmt.Errorf("line %d: %s before first FROM", inst.Line, inst.Keyword)
		}
		last := &f.Stages[len(f.Stages)-1]
		last.Instructions = append(last.Instructions, inst)
	}

	if len(f.Stages) == 0 {
		return nil, fmt.Errorf("no FROM instruction")
	}
	return f, nil
}

// StageByName returns the first stage with the given name (case-insensitive).
func (f *File) StageByName(name string) *Stage {
	for i := range f.Stages {
		if f.Stages[i].Name != "" && strings.EqualFold(f.Stages[i].Name, name) {
			return &f.Stages[i]
		}
	}
	return nil
}

// Flag returns the value of the named flag and whether it was present.
// A bare --name flag reports an empty value with ok == true.
func (in Instruction) Flag(name string) (string, bool) {
	for _, fl := range in.Flags {
		if strings.EqualFold(fl.Name, name) {
			return fl.Value, true
		}
	}
	return "", false
}

func supportsFlags(kw string) bool {
	switch kw {
	case "FROM", "RUN", "COPY", "ADD":
		return true
	}
	return false
}

func supportsJSON(kw string) bool {
	switch kw {
	case "RUN", "CMD", "ENTRYPOINT", "COPY", "ADD", "VOLUME":
		return true
	}
	return false
}

func parseFrom(inst Instruction) (*Stage, error) {
	args := strings.TrimSpace(inst.Args)
	if args == "" {
		return nil, fmt.Errorf("line %d: FROM requires an image reference", inst.Line)
	}
	fields := strings.Fields(args)
	switch len(fields) {
	case 1:
	case 3:
		if !strings.EqualFold(fields[1], "AS") {
			return nil, fmt.Errorf("line %d: malformed FROM %q", inst.Line, args)
		}
	default:
		return nil, fmt.Errorf("line %d: malformed FROM %q", inst.Line, args)
	}
	st := &Stage{Base: fields[0], FromLine: inst.Line}
	if len(fields) == 3 {
		st.Name = fields[2]
	}
	if p, ok := inst.Flag("platform"); ok {
		st.Platform = p
	}
	return st, nil
}

// parseDirectives consumes the leading parser-directive block and returns
// the effective escape character and the index of the first non-directive line.
func parseDirectives(lines []string) (byte, int) {
	esc := byte('\\')
	i := 0
	for ; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "#") {
			break
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "#"))
		eq := strings.IndexByte(body, '=')
		if eq <= 0 {
			// Ordinary comment ends the directive block.
			break
		}
		key := strings.ToLower(strings.TrimSpace(body[:eq]))
		val := strings.TrimSpace(body[eq+1:])
		switch key {
		case "escape":
			if val == "`" || val == "\\" {
				esc = val[0]
				continue
			}
			// Invalid escape value: stop treating lines as directives and let
			// the build fail later if it matters.
			return esc, i
		case "syntax", "check":
			continue
		default:
			return esc, i
		}
	}
	return esc, i
}

type logicalLine struct {
	text string
	line int
}

// scanLogicalLines joins escaped newlines, strips comment and blank lines, and
// records the 1-based line number each logical line starts on.
func scanLogicalLines(body string, esc byte) []logicalLine {
	raw := strings.Split(body, "\n")
	var out []logicalLine
	for i := 0; i < len(raw); {
		line := raw[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++
			continue
		}
		start := i + 1
		var b strings.Builder
		for {
			cur := raw[i]
			rtrim := strings.TrimRight(cur, " \t")
			if len(rtrim) > 0 && rtrim[len(rtrim)-1] == esc {
				b.WriteString(rtrim[:len(rtrim)-1])
				i++
				// Comment and blank lines inside a continuation are ignored.
				for i < len(raw) {
					t := strings.TrimSpace(raw[i])
					if t == "" || strings.HasPrefix(t, "#") {
						i++
						continue
					}
					break
				}
				if i >= len(raw) {
					break
				}
				continue
			}
			b.WriteString(cur)
			i++
			break
		}
		out = append(out, logicalLine{text: b.String(), line: start})
	}
	return out
}

func splitKeyword(s string) (kw, rest string) {
	for i, r := range s {
		if r == ' ' || r == '\t' {
			return s[:i], s[i+1:]
		}
	}
	return s, ""
}

func parseFlags(s string) ([]Flag, string) {
	var flags []Flag
	for strings.HasPrefix(s, "--") {
		end := strings.IndexAny(s, " \t")
		tok := s
		if end >= 0 {
			tok = s[:end]
		}
		if len(tok) <= 2 {
			break
		}
		name, val, _ := strings.Cut(tok[2:], "=")
		if name == "" {
			break
		}
		flags = append(flags, Flag{Name: name, Value: val})
		if end < 0 {
			return flags, ""
		}
		s = strings.TrimLeft(s[end:], " \t")
	}
	return flags, s
}
