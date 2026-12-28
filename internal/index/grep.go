package index

import (
	"bytes"

	"github.com/hound-search/hound/internal/codesearch/regexp"
)

var nl = []byte{'\n'}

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

func grepBytes(
	buf []byte,
	re *regexp.Regexp,
	nctx int,
	fn func(line []byte, lineno int, before [][]byte, after [][]byte) (bool, error)) error {

	lineno := 0
	for {
		if len(buf) == 0 {
			return nil
		}

		m := re.Match(buf, true, true)
		if m < 0 {
			return nil
		}

		// start of matched line.
		str := bytes.LastIndex(buf[:m], nl) + 1

		//end of previous line
		endl := str - 1
		if endl < 0 {
			endl = 0
		}

		//end of current line
		end := m + 1
		if end > len(buf) {
			end = len(buf)
		}

		lineno += countLines(buf[:str])

		more, err := fn(
			bytes.TrimRight(buf[str:end], "\n"),
			lineno+1,
			lastNLines(buf[:endl], nctx),
			firstNLines(buf[end:], nctx))
		if err != nil {
			return err
		}
		if !more {
			return nil
		}

		lineno++
		buf = buf[end:]
	}
}
