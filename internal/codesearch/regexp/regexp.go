// Copyright 2011 The Go Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package regexp implements regular expression search tuned for
// use in grep-like programs.
package regexp

import (
	"bytes"
	"regexp"
	"regexp/syntax"
	"strings"
)

func bug() {
	panic("codesearch/regexp: internal error")
}

type foldLiteral struct {
	lower           []byte
	anchorIdx       int
	anchorLo        byte
	anchorHi        byte
	hasNonASCIIFold bool
}

// Regexp is the representation of a compiled regular expression.
// A Regexp is NOT SAFE for concurrent use by multiple goroutines.
type Regexp struct {
	Syntax   *syntax.Regexp
	expr     string // original expression
	m        matcher
	exactLit []byte
	reqLit   []byte
	exactF   *foldLiteral
	reqF     *foldLiteral
}

// String returns the source text used to compile the regular expression.
func (re *Regexp) String() string {
	return re.expr
}

// Rank ASCII letters by rarity in source code to minimize false-positive anchor hits.
var asciiLetterRarity = [26]uint8{
	3, 17, 10, 11, 1, 14, 15, 13, 4, 24, 20, 8, 12,
	5, 6, 16, 26, 7, 9, 2, 18, 22, 19, 23, 21, 25,
}

func makeFoldLiteral(runes []rune) *foldLiteral {
	if len(runes) == 0 {
		return nil
	}
	lower := make([]byte, len(runes))
	anchorIdx := -1
	bestScore := -1
	hasNonASCIIFold := false

	for i, r := range runes {
		if r == '\n' || r >= 0x80 {
			return nil
		}
		b := byte(r)
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		lower[i] = b
		// 'k' folds to U+212A (KELVIN SIGN) and 's' folds to U+017F (LONG S), so
		// neither can serve as an ASCII-only anchor without missing Unicode matches.
		if b == 'k' || b == 's' {
			hasNonASCIIFold = true
			continue
		}
		score := 100 // non-letters need only one IndexByte scan
		if b >= 'a' && b <= 'z' {
			score = int(asciiLetterRarity[b-'a'])
		}
		if score > bestScore {
			bestScore = score
			anchorIdx = i
		}
	}
	if anchorIdx < 0 {
		return nil
	}
	lo := lower[anchorIdx]
	hi := lo
	if lo >= 'a' && lo <= 'z' {
		hi = lo - ('a' - 'A')
	}
	return &foldLiteral{
		lower:           lower,
		anchorIdx:       anchorIdx,
		anchorLo:        lo,
		anchorHi:        hi,
		hasNonASCIIFold: hasNonASCIIFold,
	}
}

func extractExactLiteral(sre *syntax.Regexp) ([]byte, *foldLiteral) {
	for sre.Op == syntax.OpCapture && len(sre.Sub) == 1 {
		sre = sre.Sub[0]
	}
	if sre.Op != syntax.OpLiteral || len(sre.Rune) == 0 {
		return nil, nil
	}
	for _, r := range sre.Rune {
		if r == '\n' {
			return nil, nil
		}
	}
	if sre.Flags&syntax.FoldCase != 0 {
		return nil, makeFoldLiteral(sre.Rune)
	}
	return []byte(string(sre.Rune)), nil
}

func extractRequiredLiteral(sre *syntax.Regexp) ([]byte, *foldLiteral) {
	var bestExact []byte
	var bestFold *foldLiteral
	var walk func(*syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpLiteral:
			if len(re.Rune) == 0 {
				return
			}
			for _, r := range re.Rune {
				if r == '\n' {
					return
				}
			}
			if re.Flags&syntax.FoldCase != 0 {
				if fl := makeFoldLiteral(re.Rune); fl != nil && len(fl.lower) >= 2 && (bestFold == nil || len(fl.lower) > len(bestFold.lower)) {
					bestFold = fl
				}
				return
			}
			b := []byte(string(re.Rune))
			if len(b) >= 2 && len(b) > len(bestExact) {
				bestExact = b
			}
		case syntax.OpCapture, syntax.OpPlus:
			if len(re.Sub) == 1 {
				walk(re.Sub[0])
			}
		case syntax.OpConcat:
			for _, sub := range re.Sub {
				walk(sub)
			}
		}
	}
	walk(sre)
	if len(bestExact) > 0 {
		return bestExact, nil
	}
	return nil, bestFold
}

func indexFoldByte(b []byte, lo, hi byte) int {
	i := bytes.IndexByte(b, lo)
	if lo == hi {
		return i
	}
	if i < 0 {
		return bytes.IndexByte(b, hi)
	}
	if j := bytes.IndexByte(b[:i], hi); j >= 0 {
		return j
	}
	return i
}

func indexFoldByteString(s string, lo, hi byte) int {
	i := strings.IndexByte(s, lo)
	if lo == hi {
		return i
	}
	if i < 0 {
		return strings.IndexByte(s, hi)
	}
	if j := strings.IndexByte(s[:i], hi); j >= 0 {
		return j
	}
	return i
}

func equalFoldASCII(b, lower []byte) bool {
	for i, c := range lower {
		x := b[i]
		if x == c {
			continue
		}
		if x >= 'A' && x <= 'Z' && x+('a'-'A') == c {
			continue
		}
		return false
	}
	return true
}

func equalFoldASCIIString(s string, lower []byte) bool {
	for i, c := range lower {
		x := s[i]
		if x == c {
			continue
		}
		if x >= 'A' && x <= 'Z' && x+('a'-'A') == c {
			continue
		}
		return false
	}
	return true
}

func hasHighByte(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return true
		}
	}
	return false
}

func hasHighByteString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

// Compile parses a regular expression and returns, if successful,
// a Regexp object that can be used to match against lines of text.
func Compile(expr string) (*Regexp, error) {
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return nil, err
	}
	sre := re.Simplify()
	prog, err := syntax.Compile(sre)
	if err != nil {
		return nil, err
	}
	if err := toByteProg(prog); err != nil {
		return nil, err
	}
	exactLit, exactF := extractExactLiteral(sre)
	r := &Regexp{
		Syntax:   re,
		expr:     expr,
		exactLit: exactLit,
		exactF:   exactF,
	}
	if r.exactLit == nil && r.exactF == nil {
		r.reqLit, r.reqF = extractRequiredLiteral(sre)
	}
	if err := r.m.init(prog); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Regexp) Match(b []byte, beginText, endText bool) (end int) {
	if len(r.exactLit) > 0 {
		var idx int
		if len(r.exactLit) == 1 {
			idx = bytes.IndexByte(b, r.exactLit[0])
		} else {
			idx = bytes.Index(b, r.exactLit)
		}
		if idx < 0 {
			return -1
		}
		after := idx + len(r.exactLit)
		if nl := bytes.IndexByte(b[after:], '\n'); nl >= 0 {
			return after + nl
		}
		return len(b)
	}
	if r.exactF != nil {
		return r.matchFold(b, r.exactF, true, beginText, endText)
	}
	if len(r.reqLit) > 0 {
		pos := 0
		for pos < len(b) {
			idx := bytes.Index(b[pos:], r.reqLit)
			if idx < 0 {
				return -1
			}
			hit := pos + idx
			lineStart := pos + bytes.LastIndexByte(b[pos:hit], '\n') + 1
			after := hit + len(r.reqLit)
			lineEnd := len(b)
			if nl := bytes.IndexByte(b[after:], '\n'); nl >= 0 {
				lineEnd = after + nl
			}
			if r.m.match(b[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(b)) >= 0 {
				return lineEnd
			}
			if lineEnd == len(b) {
				return -1
			}
			pos = lineEnd + 1
		}
		return -1
	}
	if r.reqF != nil {
		return r.matchFold(b, r.reqF, false, beginText, endText)
	}
	return r.m.match(b, beginText, endText)
}

func (r *Regexp) matchFold(b []byte, fl *foldLiteral, exact, beginText, endText bool) int {
	n := len(fl.lower)
	pos := 0
	for pos < len(b) {
		idx := indexFoldByte(b[pos:], fl.anchorLo, fl.anchorHi)
		if idx < 0 {
			return -1
		}
		hit := pos + idx
		start := hit - fl.anchorIdx
		if start >= 0 && start+n <= len(b) && equalFoldASCII(b[start:start+n], fl.lower) {
			after := start + n
			lineEnd := len(b)
			if nl := bytes.IndexByte(b[after:], '\n'); nl >= 0 {
				lineEnd = after + nl
			}
			if exact {
				return lineEnd
			}
			lineStart := bytes.LastIndexByte(b[:start], '\n') + 1
			if r.m.match(b[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(b)) >= 0 {
				return lineEnd
			}
			if lineEnd == len(b) {
				return -1
			}
			pos = lineEnd + 1
			continue
		}
		if fl.hasNonASCIIFold {
			// U+017F (2 bytes) and U+212A (3 bytes) can widen a match up to 3x around the anchor.
			winStart := hit - 3*fl.anchorIdx
			if winStart < 0 {
				winStart = 0
			}
			winEnd := hit + 3*(n-fl.anchorIdx)
			if winEnd > len(b) {
				winEnd = len(b)
			}
			if hasHighByte(b[winStart:winEnd]) {
				lineStart := bytes.LastIndexByte(b[:hit], '\n') + 1
				lineEnd := len(b)
				if nl := bytes.IndexByte(b[hit:], '\n'); nl >= 0 {
					lineEnd = hit + nl
				}
				if r.m.match(b[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(b)) >= 0 {
					return lineEnd
				}
				if lineEnd == len(b) {
					return -1
				}
				pos = lineEnd + 1
				continue
			}
		}
		pos = hit + 1
	}
	return -1
}

func (r *Regexp) MatchString(s string, beginText, endText bool) (end int) {
	if len(r.exactLit) > 0 {
		lit := string(r.exactLit)
		var idx int
		if len(lit) == 1 {
			idx = strings.IndexByte(s, lit[0])
		} else {
			idx = strings.Index(s, lit)
		}
		if idx < 0 {
			return -1
		}
		after := idx + len(lit)
		if nl := strings.IndexByte(s[after:], '\n'); nl >= 0 {
			return after + nl
		}
		return len(s)
	}
	if r.exactF != nil {
		return r.matchFoldString(s, r.exactF, true, beginText, endText)
	}
	if len(r.reqLit) > 0 {
		lit := string(r.reqLit)
		pos := 0
		for pos < len(s) {
			idx := strings.Index(s[pos:], lit)
			if idx < 0 {
				return -1
			}
			hit := pos + idx
			lineStart := pos + strings.LastIndexByte(s[pos:hit], '\n') + 1
			after := hit + len(lit)
			lineEnd := len(s)
			if nl := strings.IndexByte(s[after:], '\n'); nl >= 0 {
				lineEnd = after + nl
			}
			if r.m.matchString(s[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(s)) >= 0 {
				return lineEnd
			}
			if lineEnd == len(s) {
				return -1
			}
			pos = lineEnd + 1
		}
		return -1
	}
	if r.reqF != nil {
		return r.matchFoldString(s, r.reqF, false, beginText, endText)
	}
	return r.m.matchString(s, beginText, endText)
}

func (r *Regexp) matchFoldString(s string, fl *foldLiteral, exact, beginText, endText bool) int {
	n := len(fl.lower)
	pos := 0
	for pos < len(s) {
		idx := indexFoldByteString(s[pos:], fl.anchorLo, fl.anchorHi)
		if idx < 0 {
			return -1
		}
		hit := pos + idx
		start := hit - fl.anchorIdx
		if start >= 0 && start+n <= len(s) && equalFoldASCIIString(s[start:start+n], fl.lower) {
			after := start + n
			lineEnd := len(s)
			if nl := strings.IndexByte(s[after:], '\n'); nl >= 0 {
				lineEnd = after + nl
			}
			if exact {
				return lineEnd
			}
			lineStart := strings.LastIndexByte(s[:start], '\n') + 1
			if r.m.matchString(s[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(s)) >= 0 {
				return lineEnd
			}
			if lineEnd == len(s) {
				return -1
			}
			pos = lineEnd + 1
			continue
		}
		if fl.hasNonASCIIFold {
			winStart := hit - 3*fl.anchorIdx
			if winStart < 0 {
				winStart = 0
			}
			winEnd := hit + 3*(n-fl.anchorIdx)
			if winEnd > len(s) {
				winEnd = len(s)
			}
			if hasHighByteString(s[winStart:winEnd]) {
				lineStart := strings.LastIndexByte(s[:hit], '\n') + 1
				lineEnd := len(s)
				if nl := strings.IndexByte(s[hit:], '\n'); nl >= 0 {
					lineEnd = hit + nl
				}
				if r.m.matchString(s[lineStart:lineEnd], beginText && lineStart == 0, endText && lineEnd == len(s)) >= 0 {
					return lineEnd
				}
				if lineEnd == len(s) {
					return -1
				}
				pos = lineEnd + 1
				continue
			}
		}
		pos = hit + 1
	}
	return -1
}

// QuoteMeta returns a string that escapes all regular expression
// metacharacters inside the argument text.
func QuoteMeta(s string) string {
	return regexp.QuoteMeta(s)
}
