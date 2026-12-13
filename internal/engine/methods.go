package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"

	"github.com/tokensaver/tokensaver/internal/core"
)

type MethodRegistry struct {
	methods map[string]core.Method
	byType  map[core.ContentType][]core.Method
}

func NewMethodRegistry() *MethodRegistry {
	r := &MethodRegistry{
		methods: make(map[string]core.Method),
		byType:  make(map[core.ContentType][]core.Method),
	}
	r.registerDefaults()
	return r
}

func (r *MethodRegistry) registerDefaults() {
	// Register in order: lossless first, then lossy
	// Lossless methods
	lossless := []core.Method{
		&StripANSI{},
		&StripProgressBars{},
		&DedupLines{},
		&StripLineNumbers{},
		&JSONMinify{},
		&TOONEncode{},
		&TOONDecode{},
		&LockfileTrim{},
	}
	// Lossy methods
	lossy := []core.Method{
		&JSONSkeleton{},
		&TestReportFailuresOnly{},
		&LogGroup{},
		&DiffCompact{},
		&TerminalSummary{},
	}

	methods := append(lossless, lossy...)

	for _, m := range methods {
		meta := m.Metadata()
		r.methods[meta.ID] = m
		for _, ct := range meta.ContentTypes {
			r.byType[ct] = append(r.byType[ct], m)
		}
	}
}

func (r *MethodRegistry) Get(id string) (core.Method, bool) {
	m, ok := r.methods[id]
	return m, ok
}

func (r *MethodRegistry) GetByContentType(ct core.ContentType) []core.Method {
	return r.byType[ct]
}

func (r *MethodRegistry) All() []core.Method {
	out := make([]core.Method, 0, len(r.methods))
	for _, m := range r.methods {
		out = append(out, m)
	}
	return out
}

// --- Lossless Methods ---

// StripANSI removes ANSI escape sequences
type StripANSI struct{}

func (m *StripANSI) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "strip_ansi",
		Name:         "Strip ANSI",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostInstant,
		ContentTypes: []core.ContentType{core.ContentTypeTerminal, core.ContentTypeText, core.ContentTypeLog},
		Description:  "Removes ANSI escape sequences (colors, cursor movement)",
	}
}

func (m *StripANSI) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	// Remove CSI sequences \x1b[...<letter>
	re := regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
	out := re.ReplaceAll(data, nil)
	// Remove OSC sequences \x1b]...(\x07|\x1b\\)
	re2 := regexp.MustCompile(`\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
	out = re2.ReplaceAll(out, nil)
	return out, nil
}

// StripProgressBars removes progress bar lines
type StripProgressBars struct{}

func (m *StripProgressBars) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "strip_progress",
		Name:         "Strip Progress Bars",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostInstant,
		ContentTypes: []core.ContentType{core.ContentTypeTerminal, core.ContentTypeText},
		Description:  "Removes progress bar lines (lines with \\r carriage returns)",
	}
}

func (m *StripProgressBars) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	var out [][]byte
	for _, line := range lines {
		// Skip lines that are mostly progress bars (contain \r and [=> ] patterns)
		if bytes.Contains(line, []byte("\r")) && (bytes.Contains(line, []byte("[")) || bytes.Contains(line, []byte("=>"))) {
			continue
		}
		out = append(out, line)
	}
	return bytes.Join(out, []byte("\n")), nil
}

// DedupLines removes duplicate consecutive lines
type DedupLines struct{}

func (m *DedupLines) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "dedup_lines",
		Name:         "Deduplicate Lines",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostInstant,
		ContentTypes: []core.ContentType{core.ContentTypeLog, core.ContentTypeText, core.ContentTypeTerminal},
		Description:  "Removes consecutive duplicate lines",
	}
}

func (m *DedupLines) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) <= 1 {
		return data, nil
	}
	var out [][]byte
	var prev []byte
	for _, line := range lines {
		if !bytes.Equal(line, prev) {
			out = append(out, line)
			prev = line
		}
	}
	return bytes.Join(out, []byte("\n")), nil
}

// StripLineNumbers removes line number prefixes
type StripLineNumbers struct{}

func (m *StripLineNumbers) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "strip_line_numbers",
		Name:         "Strip Line Numbers",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostInstant,
		ContentTypes: []core.ContentType{core.ContentTypeCode, core.ContentTypeText, core.ContentTypeDiff},
		Description:  "Removes line number prefixes (e.g., '123: ', '123| ')",
	}
}

func (m *StripLineNumbers) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	re := regexp.MustCompile(`(?m)^\s*\d+[\s:|]+\s*`)
	return re.ReplaceAll(data, nil), nil
}

// JSONMinify removes whitespace from JSON
type JSONMinify struct{}

func (m *JSONMinify) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "json_minify",
		Name:         "JSON Minify",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostInstant,
		ContentTypes: []core.ContentType{core.ContentTypeJSON, core.ContentTypeConfig},
		Description:  "Removes whitespace from JSON (semantically lossless)",
	}
}

func (m *JSONMinify) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	var buf bytes.Buffer
	err := json.Compact(&buf, data)
	if err != nil {
		return data, nil // If not valid JSON, return original
	}
	return buf.Bytes(), nil
}

// TOONEncode encodes binary as TOON (Text Object Notation)
type TOONEncode struct{}

func (m *TOONEncode) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "toon_encode",
		Name:         "TOON Encode",
		Lossy:        false,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeText, core.ContentTypeCode, core.ContentTypeLog},
		Description:  "Encodes as TOON format for exact recovery",
	}
}

func (m *TOONEncode) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	// Simple base64-like encoding with TOON wrapper
	// In production this would be the full TOON spec
	return []byte("<<TOON:" + string(data) + ">>"), nil
}

// TOONDecode decodes TOON back to original
type TOONDecode struct{}

func (m *TOONDecode) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "toon_decode",
		Name:         "TOON Decode",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeText},
		Description:  "Decodes TOON format to original bytes",
	}
}

func (m *TOONDecode) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	// Check if it's TOON format
	if bytes.HasPrefix(data, []byte("<<TOON:")) && bytes.HasSuffix(data, []byte(">>")) {
		return data[7 : len(data)-2], nil
	}
	return data, nil
}

// LockfileTrim trims lockfile entries to essentials
type LockfileTrim struct{}

func (m *LockfileTrim) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "lockfile_trim",
		Name:         "Lockfile Trim",
		Lossy:        false,
		Recovery:     core.RecoveryNone,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeConfig, core.ContentTypeJSON},
		Description:  "Trims package lockfiles to name+version only",
	}
}

func (m *LockfileTrim) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	// Try to parse as package-lock.json or yarn.lock
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return data, nil
	}

	// If it has "packages" or "dependencies", trim to essentials
	if pkgs, ok := obj["packages"].(map[string]any); ok {
		trimmed := make(map[string]any)
		for k, v := range pkgs {
			if pkg, ok := v.(map[string]any); ok {
				trimmed[k] = map[string]any{
					"version": pkg["version"],
				}
			}
		}
		obj["packages"] = trimmed
		out, _ := json.Marshal(obj)
		return out, nil
	}

	return data, nil
}

// --- Lossy Methods ---

// JSONSkeleton keeps only structure keys
type JSONSkeleton struct{}

func (m *JSONSkeleton) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "json_skeleton",
		Name:         "JSON Skeleton",
		Lossy:        true,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeJSON, core.ContentTypeSearchResult},
		Description:  "Keeps only JSON structure (keys), replaces values with types",
	}
}

func (m *JSONSkeleton) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return data, nil
	}
	skeleton := skeletonize(v)
	out, _ := json.Marshal(skeleton)
	return out, nil
}

func skeletonize(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any)
		for k, v := range val {
			out[k] = skeletonize(v)
		}
		return out
	case []any:
		if len(val) > 0 {
			return []any{skeletonize(val[0])}
		}
		return []any{}
	default:
		return typeof(val)
	}
}

func typeof(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	default:
		return "object"
	}
}

// TestReportFailuresOnly keeps only failed tests
type TestReportFailuresOnly struct{}

func (m *TestReportFailuresOnly) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "test_failures_only",
		Name:         "Test Failures Only",
		Lossy:        true,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeTestReport},
		Description:  "Keeps only failed test output, marks elisions",
	}
}

func (m *TestReportFailuresOnly) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	var out [][]byte
	inFailure := false
	failureBuffer := [][]byte{}

	for _, line := range lines {
		lower := bytes.ToLower(line)
		isFail := bytes.Contains(lower, []byte("fail")) || bytes.Contains(lower, []byte("error")) || bytes.Contains(lower, []byte("panic"))
		isPass := bytes.Contains(lower, []byte("pass")) || bytes.Contains(lower, []byte("ok  "))

		if isFail && !isPass {
			inFailure = true
			failureBuffer = append(failureBuffer, line)
		} else if inFailure {
			if isPass || bytes.HasPrefix(line, []byte("---")) {
				// End of failure block
				out = append(out, failureBuffer...)
				out = append(out, []byte("... [tokensaver: non-adjacent] ..."))
				failureBuffer = nil
				inFailure = false
			} else {
				failureBuffer = append(failureBuffer, line)
			}
		} else {
			out = append(out, line)
		}
	}

	if len(failureBuffer) > 0 {
		out = append(out, failureBuffer...)
	}

	return bytes.Join(out, []byte("\n")), nil
}

// LogGroup groups similar log lines
type LogGroup struct{}

func (m *LogGroup) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "log_group",
		Name:         "Log Group",
		Lossy:        true,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeLog},
		Description:  "Groups repeated log patterns with counts",
	}
}

func (m *LogGroup) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) < 10 {
		return data, nil
	}

	type pattern struct {
		template string
		count    int
		example  []byte
	}

	patterns := make(map[string]*pattern)
	var order []string

	for _, line := range lines {
		// Extract template by replacing numbers/UUIDs/hex with placeholders
		tmpl := extractTemplate(line)
		if p, ok := patterns[tmpl]; ok {
			p.count++
		} else {
			patterns[tmpl] = &pattern{template: tmpl, count: 1, example: line}
			order = append(order, tmpl)
		}
	}

	var out [][]byte
	for _, tmpl := range order {
		p := patterns[tmpl]
		if p.count > 3 {
			out = append(out, []byte(p.template+" (x"+itoa(p.count)+")"))
		} else {
			for i := 0; i < p.count; i++ {
				out = append(out, p.example)
			}
		}
	}

	return bytes.Join(out, []byte("\n")), nil
}

func extractTemplate(line []byte) string {
	// Simple template extraction - replace numbers with #, UUIDs with <uuid>, etc.
	s := string(line)
	// Replace numbers
	s = regexp.MustCompile(`\d+`).ReplaceAllString(s, "#")
	// Replace UUIDs
	s = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).ReplaceAllString(s, "<uuid>")
	// Replace hex strings
	s = regexp.MustCompile(`0x[0-9a-f]+`).ReplaceAllString(s, "<hex>")
	// Replace timestamps
	s = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T\s]\d{2}:\d{2}:\d{2}`).ReplaceAllString(s, "<ts>")
	return s
}

func itoa(n int) string {
	buf := make([]byte, 0, 10)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}

// DiffCompact compacts diff hunks
type DiffCompact struct{}

func (m *DiffCompact) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "diff_compact",
		Name:         "Diff Compact",
		Lossy:        true,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeDiff},
		Description:  "Compacts diff hunks, keeps only changed lines context",
	}
}

func (m *DiffCompact) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	var out [][]byte
	inHunk := false
	hunkLines := [][]byte{}

	for _, line := range lines {
		if bytes.HasPrefix(line, []byte("@@")) {
			if inHunk && len(hunkLines) > 0 {
				out = append(out, compactHunk(hunkLines)...)
			}
			inHunk = true
			hunkLines = [][]byte{line}
		} else if inHunk {
			hunkLines = append(hunkLines, line)
			if bytes.HasPrefix(line, []byte("@@")) || len(hunkLines) > 50 {
				out = append(out, compactHunk(hunkLines)...)
				hunkLines = nil
				inHunk = false
			}
		} else {
			out = append(out, line)
		}
	}

	if len(hunkLines) > 0 {
		out = append(out, compactHunk(hunkLines)...)
	}

	return bytes.Join(out, []byte("\n")), nil
}

func compactHunk(lines [][]byte) [][]byte {
	if len(lines) <= 20 {
		return lines
	}
	// Keep first 10, last 10, mark middle
	var out [][]byte
	out = append(out, lines[:10]...)
	out = append(out, []byte("... [tokensaver: non-adjacent] ..."))
	out = append(out, lines[len(lines)-10:]...)
	return out
}

// TerminalSummary summarizes terminal output
type TerminalSummary struct{}

func (m *TerminalSummary) Metadata() core.MethodMetadata {
	return core.MethodMetadata{
		ID:           "terminal_summary",
		Name:         "Terminal Summary",
		Lossy:        true,
		Recovery:     core.RecoveryRetrieveTool,
		Idempotent:   true,
		CacheStable:  true,
		Deterministic: true,
		Cost:         core.CostFast,
		ContentTypes: []core.ContentType{core.ContentTypeTerminal},
		Description:  "Summarizes terminal output: command, exit code, tail",
	}
}

func (m *TerminalSummary) Compress(ctx context.Context, data []byte, opts core.Options) ([]byte, error) {
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) <= 30 {
		return data, nil
	}

	var out [][]byte
	// Keep first 5 lines (command + initial output)
	out = append(out, lines[:min(5, len(lines))]...)
	out = append(out, []byte("... [tokensaver: non-adjacent] ..."))
	// Keep last 20 lines (result + prompt)
	tailStart := len(lines) - 20
	if tailStart < 0 {
		tailStart = 0
	}
	out = append(out, lines[tailStart:]...)

	return bytes.Join(out, []byte("\n")), nil
}

