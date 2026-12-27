// Copyright 2011 The Go Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package index

import (
	"os"
	"testing"
)

var postFiles = map[string]string{
	"file0": "",
	"file1": "Google Code Search",
	"file2": "Google Code Project Hosting",
	"file3": "Google Web Search",
}

func tri(x, y, z byte) uint32 {
	return uint32(x)<<16 | uint32(y)<<8 | uint32(z)
}

func TestTrivialPosting(t *testing.T) {
	f, _ := os.CreateTemp("", "index-test")
	defer func() { _ = os.Remove(f.Name()) }()
	out := f.Name()
	buildIndex(out, nil, postFiles)
	ix := Open(out)
	if l := ix.PostingList(tri('S', 'e', 'a')); !equalList(l, []uint32{1, 3}) {
		t.Errorf("PostingList(Sea) = %v, want [1 3]", l)
	}
	if l := ix.PostingList(tri('G', 'o', 'o')); !equalList(l, []uint32{1, 2, 3}) {
		t.Errorf("PostingList(Goo) = %v, want [1 2 3]", l)
	}
	if l := ix.PostingAnd(ix.PostingList(tri('S', 'e', 'a')), tri('G', 'o', 'o')); !equalList(l, []uint32{1, 3}) {
		t.Errorf("PostingList(Sea&Goo) = %v, want [1 3]", l)
	}
	if l := ix.PostingAnd(ix.PostingList(tri('G', 'o', 'o')), tri('S', 'e', 'a')); !equalList(l, []uint32{1, 3}) {
		t.Errorf("PostingList(Goo&Sea) = %v, want [1 3]", l)
	}
	if l := ix.PostingOr(ix.PostingList(tri('S', 'e', 'a')), tri('G', 'o', 'o')); !equalList(l, []uint32{1, 2, 3}) {
		t.Errorf("PostingList(Sea|Goo) = %v, want [1 2 3]", l)
	}
	if l := ix.PostingOr(ix.PostingList(tri('G', 'o', 'o')), tri('S', 'e', 'a')); !equalList(l, []uint32{1, 2, 3}) {
		t.Errorf("PostingList(Goo|Sea) = %v, want [1 2 3]", l)
	}
}

func TestPostingQueryOrderingAndEarlyExit(t *testing.T) {
	f, err := os.CreateTemp("", "index-test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(f.Name()) }()

	// Build an index where "com" appears in almost every file (0..99),
	// "mid" appears in early files (0..9), and "rar" appears only in file 2.
	files := make(map[string]string, 100)
	for i := 0; i < 100; i++ {
		name := string(rune('a'+i/26)) + string(rune('a'+i%26))
		body := "common token here"
		if i < 10 {
			body += " middle"
		}
		if i == 2 {
			body += " rarexyz"
		}
		files[name] = body
	}

	out := f.Name()
	buildIndex(out, nil, files)
	ix := Open(out)
	defer func() { _ = ix.Close() }()

	// Rarest trigram ("xyz") is last alphabetically; result must match only file 2.
	q := &Query{Op: QAnd, Trigram: []string{"com", "mid", "xyz"}}
	if got := ix.PostingQuery(q); !equalList(got, []uint32{2}) {
		t.Errorf("PostingQuery(com & mid & xyz) = %v, want [2]", got)
	}

	// Absent trigram ("zzz") last alphabetically must short-circuit to empty.
	qMissing := &Query{Op: QAnd, Trigram: []string{"com", "mid", "zzz"}}
	if got := ix.PostingQuery(qMissing); len(got) != 0 {
		t.Errorf("PostingQuery(com & mid & zzz) = %v, want []", got)
	}

	// Nested QAnd with QOr sub-query exercises non-nil restrict and early exit.
	qNested := &Query{
		Op:      QAnd,
		Trigram: []string{"com", "mid"},
		Sub: []*Query{
			{Op: QOr, Trigram: []string{"xyz", "zzz"}},
		},
	}
	if got := ix.PostingQuery(qNested); !equalList(got, []uint32{2}) {
		t.Errorf("PostingQuery(nested) = %v, want [2]", got)
	}

	// Direct PostingAnd where list ends well before posting list tail.
	if got := ix.PostingAnd([]uint32{1, 2}, tri('c', 'o', 'm')); !equalList(got, []uint32{1, 2}) {
		t.Errorf("PostingAnd([1 2], com) = %v, want [1 2]", got)
	}
}

func equalList(x, y []uint32) bool {
	if len(x) != len(y) {
		return false
	}
	for i, xi := range x {
		if xi != y[i] {
			return false
		}
	}
	return true
}
