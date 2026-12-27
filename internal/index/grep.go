package index

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"

	"github.com/hound-search/hound/internal/codesearch/regexp"
)

const defaultGrepChunkSize = 64 << 10

var nl = []byte{'\n'}

type grepper struct {
	buf []byte
}

func countLines(b []byte) int {
	n := 0
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		n++
		b = b[i+1:]
	}
	return n
}

func (g *grepper) grepFile(filename string, re *regexp.Regexp, nctx int,
	fn func(line []byte, lineno int, before [][]byte, after [][]byte) (bool, error)) error {
	r, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	c, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	return g.grep(c, re, nctx, fn)
}

func lastNLines(buf []byte, n int) [][]byte {
	if len(buf) == 0 || n == 0 {
		return nil
	}

	r := make([][]byte, n)
	for i := 0; i < n; i++ {
		m := bytes.LastIndex(buf, nl)
		if m < 0 {
			if len(buf) == 0 {
				return r[n-i:]
			}
			r[n-i-1] = buf
			return r[n-i-1:]
		}
		r[n-i-1] = buf[m+1:]
		buf = buf[:m]
	}

	return r
}

func firstNLines(buf []byte, n int) [][]byte {
	if len(buf) == 0 || n == 0 {
		return nil
	}

	r := make([][]byte, n)
	for i := 0; i < n; i++ {
		m := bytes.Index(buf, nl)
		if m < 0 {
			if len(buf) == 0 {
				return r[:i]
			}
			r[i] = buf
			return r[:i+1]
		}
		r[i] = buf[:m]
		buf = buf[m+1:]
	}
	return r
}

func findScanEnd(buf []byte, scanStart, n, nctx int) int {
	nlSeen := 0
	for i := n - 1; i >= scanStart; i-- {
		if buf[i] == '\n' {
			nlSeen++
			if nlSeen == nctx+1 {
				return i + 1
			}
		}
	}
	return -1
}

func findKeepStart(buf []byte, beforeStart, scanEnd, nctx int) int {
	if nctx == 0 || scanEnd <= beforeStart {
		return scanEnd
	}
	nlSeen := 0
	for i := scanEnd - 2; i >= beforeStart; i-- {
		if buf[i] == '\n' {
			nlSeen++
			if nlSeen == nctx {
				return i + 1
			}
		}
	}
	return beforeStart
}

// Slices passed to fn alias g.buf and are only valid during the callback.
func (g *grepper) grep(
	r io.Reader,
	re *regexp.Regexp,
	nctx int,
	fn func(line []byte, lineno int, before [][]byte, after [][]byte) (bool, error)) error {

	if g.buf == nil {
		g.buf = make([]byte, defaultGrepChunkSize)
	}

	n := 0
	scanStart := 0
	beforeStart := 0
	lineno := 0
	eof := false

	for {
		for !eof && n < len(g.buf) {
			readN, err := r.Read(g.buf[n:])
			n += readN
			if err == io.EOF {
				eof = true
			} else if err != nil {
				return err
			}
		}

		var scanEnd int
		if eof {
			scanEnd = n
		} else {
			scanEnd = findScanEnd(g.buf, scanStart, n, nctx)
			if scanEnd < 0 {
				if n == len(g.buf) {
					buf := make([]byte, len(g.buf)*2)
					copy(buf, g.buf[:n])
					g.buf = buf
				}
				continue
			}
		}

		pos := scanStart
		for pos < scanEnd {
			var chunk []byte
			if eof {
				chunk = g.buf[pos:scanEnd]
			} else {
				// Exclude the trailing '\n' at scanEnd-1 so patterns like "^"
				// do not match a phantom empty line before the next chunk.
				chunk = g.buf[pos : scanEnd-1]
			}

			m := re.Match(chunk, true, eof)
			if m < 0 {
				lineno += countLines(g.buf[pos:scanEnd])
				break
			}

			absM := pos + m
			str := pos + bytes.LastIndexByte(g.buf[pos:absM], '\n') + 1
			end := absM + 1
			if end > n {
				end = n
			}

			lineno += countLines(g.buf[pos:str])

			var beforeSlice []byte
			if str > beforeStart {
				endl := str - 1
				if endl > beforeStart {
					beforeSlice = g.buf[beforeStart:endl]
				}
			}

			more, err := fn(
				bytes.TrimRight(g.buf[str:end], "\n"),
				lineno+1,
				lastNLines(beforeSlice, nctx),
				firstNLines(g.buf[end:n], nctx))
			if err != nil {
				return err
			}
			if !more {
				return nil
			}

			lineno++
			pos = end
			beforeStart = end
		}

		if eof {
			return nil
		}

		keepStart := findKeepStart(g.buf, beforeStart, scanEnd, nctx)
		copy(g.buf, g.buf[keepStart:n])
		n -= keepStart
		scanStart = scanEnd - keepStart
		beforeStart = 0
	}
}
