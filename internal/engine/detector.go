package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/tokensaver/tokensaver/internal/core"
)

type Detector struct {
	patterns []detectionPattern
}

type detectionPattern struct {
	contentType core.ContentType
	pattern     *regexp.Regexp
	checkFunc   func([]byte) bool
	confidence  float64
	subType     string
}

func NewDetector() *Detector {
	d := &Detector{}
	d.initPatterns()
	return d
}

func (d *Detector) initPatterns() {
	d.patterns = []detectionPattern{
		{
			contentType: core.ContentTypeJSON,
			pattern:     regexp.MustCompile(`^\s*[\{\[].*[\}\]]\s*$`),
			checkFunc:   isValidJSON,
			confidence:  0.95,
		},
		{
			contentType: core.ContentTypeTestReport,
			pattern:     regexp.MustCompile(`(?i)(PASS|FAIL|ok|FAIL\s+\w+|=== RUN|--- (PASS|FAIL)|Test\s+\w+\s+(PASS|FAIL))`),
			confidence:  0.9,
		},
		{
			contentType: core.ContentTypeDiff,
			pattern:     regexp.MustCompile(`^(@@|diff --git|--- |\+\+\+ |[+-]{3})`),
			confidence:  0.95,
		},
		{
			contentType: core.ContentTypeHTML,
			pattern:     regexp.MustCompile(`(?i)<!DOCTYPE html>|<html|<head>|<body>`),
			confidence:  0.9,
		},
		{
			contentType: core.ContentTypeLog,
			pattern:     regexp.MustCompile(`(?m)^\d{4}-\d{2}-\d{2}[T\s]\d{2}:\d{2}:\d{2}|^\[?(INFO|WARN|ERROR|DEBUG|TRACE)\]?`),
			confidence:  0.85,
		},
		{
			contentType: core.ContentTypeCode,
			pattern:     regexp.MustCompile(`(?m)^(func|def|class|public|private|protected|const|let|var|import|package)\s`),
			confidence:  0.8,
		},
		{
			contentType: core.ContentTypeConfig,
			pattern:     regexp.MustCompile(`(?i)^\s*(version|name|dependencies|devDependencies|scripts|build|test)\s*:`),
			checkFunc:   isYAMLOrTOML,
			confidence:  0.8,
		},
		{
			contentType: core.ContentTypeTabular,
			pattern:     regexp.MustCompile(`(?m)^(\|.*\||\t.*\t)`),
			checkFunc:   hasMultipleRows,
			confidence:  0.75,
		},
	}
}

func (d *Detector) Detect(ctx context.Context, data []byte) core.DetectionResult {
	if len(data) == 0 {
		return core.DetectionResult{Type: core.ContentTypeUnknown, Confidence: 0}
	}

	// Check for terminal output (ANSI sequences)
	if hasANSI(data) {
		return core.DetectionResult{
			Type:       core.ContentTypeTerminal,
			Confidence: 0.9,
			SubType:    "ansi",
		}
	}

	// Check for search result patterns
	if isSearchResult(data) {
		return core.DetectionResult{
			Type:       core.ContentTypeSearchResult,
			Confidence: 0.85,
		}
	}

	// Try patterns
	for _, p := range d.patterns {
		if p.pattern.Match(data) {
			if p.checkFunc == nil || p.checkFunc(data) {
				return core.DetectionResult{
					Type:       p.contentType,
					Confidence: p.confidence,
					SubType:    p.subType,
				}
			}
		}
	}

	// Default to text
	return core.DetectionResult{
		Type:       core.ContentTypeText,
		Confidence: 0.5,
	}
}

func isValidJSON(data []byte) bool {
	var v any
	return json.Unmarshal(data, &v) == nil
}

func isYAMLOrTOML(data []byte) bool {
	// Simple heuristic
	s := string(data)
	return strings.Contains(s, ":") && (strings.Contains(s, "\n") || strings.Contains(s, "="))
}

func hasMultipleRows(data []byte) bool {
	lines := bytes.Split(data, []byte("\n"))
	count := 0
	for _, line := range lines {
		if bytes.Contains(line, []byte("|")) || bytes.Contains(line, []byte("\t")) {
			count++
			if count > 2 {
				return true
			}
		}
	}
	return false
}

func hasANSI(data []byte) bool {
	// Check for ANSI escape sequences
	return bytes.Contains(data, []byte("\x1b[")) || bytes.Contains(data, []byte("\x1b]"))
}

func isSearchResult(data []byte) bool {
	s := string(data)
	// Common search result patterns
	patterns := []string{
		"results found",
		"matches in",
		"Showing",
		"Page 1 of",
		"Total:",
	}
	for _, p := range patterns {
		if strings.Contains(strings.ToLower(s), strings.ToLower(p)) {
			return true
		}
	}
	return false
}