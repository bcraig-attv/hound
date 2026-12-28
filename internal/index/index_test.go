package index

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/hound-search/hound/internal/codesearch/index"
	"github.com/hound-search/hound/internal/vcs"
)

const (
	url = "https://www.etsy.com/"
	rev = "r420"
)

func thisDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

func buildIndex(url, rev string) (*IndexRef, error) {
	dir, err := os.MkdirTemp(os.TempDir(), "hound")
	if err != nil {
		return nil, err
	}

	var opt IndexOptions

	return Build(&opt, dir, vcs.WalkFiles(thisDir()), url, rev)
}

type fileReaderWithCloseError struct {
	io.Reader
	err error
}

func (r fileReaderWithCloseError) Close() error { return r.err }

func TestAddFileToIndexReturnsCloseError(t *testing.T) {
	dst := t.TempDir()
	pack, err := createRawPack(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pack.Close() }()
	ix := index.Create(filepath.Join(dst, "tri"))
	defer ix.Close()
	defer ix.Flush()

	closeErr := errors.New("close failed")
	readErr := errors.New("read failed")
	for _, tc := range []struct {
		name   string
		reader io.Reader
		want   error
	}{
		{name: "text", reader: strings.NewReader("hello\n")},
		{name: "non-text", reader: strings.NewReader("\xff")},
		{name: "read error", reader: iotest.ErrReader(readErr), want: readErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := addFileToIndex(ix, pack, vcs.File{
				Path: "example.txt",
				Open: func() (io.ReadCloser, error) {
					return fileReaderWithCloseError{Reader: tc.reader, err: closeErr}, nil
				},
			})
			if !errors.Is(err, closeErr) {
				t.Errorf("got %v, want close error %v", err, closeErr)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("got %v, want earlier error %v", err, tc.want)
			}
		})
	}
}

func TestSearch(t *testing.T) {
	// Build an index
	ref, err := buildIndex(url, rev)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ref.Remove(); err != nil {
			t.Errorf("Remove() error = %v", err)
		}
	}()

	// Make sure the metadata in the ref is good.
	if ref.Rev != rev {
		t.Fatalf("expected rev of %s, got %s", rev, ref.Rev)
	}

	if ref.Url != url {
		t.Fatalf("expected url of %s got %s", url, ref.Url)
	}

	// Make sure the ref can be opened.
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()

	// Make sure we can carry out a search
	if _, err := idx.Search("5a1c0dac2d9b3ea4085b30dd14375c18eab993d5", &SearchOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchWithLimits(t *testing.T) {
	// Build an index
	ref, err := buildIndex(url, rev)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ref.Remove(); err != nil {
			t.Errorf("Remove() error = %v", err)
		}
	}()

	// Make sure the ref can be opened.
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()

	// Make sure we can carry out a search within result limits
	expectedMatches := 100
	var debugBuf bytes.Buffer
	if results, err := idx.Search("8365a", &SearchOptions{MaxResults: 100}); err != nil {
		t.Fatal(err)
	} else {
		totalMatches := 0
		for _, fileWithMatch := range results.Matches {
			totalMatches += len(fileWithMatch.Matches)
			for _, match := range fileWithMatch.Matches {
				fmt.Fprintf(&debugBuf, "file: %v, line no: %d\n", fileWithMatch.Filename, match.LineNumber)
			}
		}
		if totalMatches != expectedMatches {
			t.Error(debugBuf.String())
			t.Fatalf("expected %d matches, got %d matches", expectedMatches, totalMatches)
		}
	}
}

func TestSearchStopsEarlyAtMaxResults(t *testing.T) {
	src := t.TempDir()
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("file-%02d.txt", i)
		if err := os.WriteFile(filepath.Join(src, name), []byte("needle\nneedle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ref, err := Build(&IndexOptions{}, t.TempDir(), vcs.WalkFiles(src), url, rev)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	res, err := idx.Search("needle", &SearchOptions{MaxResults: 3})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, fm := range res.Matches {
		total += len(fm.Matches)
	}
	if total != 3 {
		t.Fatalf("got %d matches, want 3", total)
	}
	if res.FilesOpened != 2 {
		t.Fatalf("FilesOpened = %d, want 2", res.FilesOpened)
	}
}

func TestRemove(t *testing.T) {
	ref, err := buildIndex(url, rev)
	if err != nil {
		t.Fatal(err)
	}

	if err := ref.Remove(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(ref.Dir()); err == nil {
		t.Fatalf("Remove did not delete directory: %s", ref.Dir())
	}
}

func TestRead(t *testing.T) {
	ref, err := buildIndex(url, rev)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ref.Remove(); err != nil {
			t.Errorf("Remove() error = %v", err)
		}
	}()

	r, err := Read(ref.Dir())
	if err != nil {
		t.Fatal(err)
	}

	if r.Url != url {
		t.Fatalf("expected url of %s, got %s", url, r.Url)
	}

	if r.Rev != rev {
		t.Fatalf("expected rev of %s, got %s", rev, r.Rev)
	}

	idx, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()
}

func TestExcludeDotFilesIgnoresSourceRootName(t *testing.T) {
	parent := t.TempDir()
	src := filepath.Join(parent, ".private")
	if err := os.MkdirAll(filepath.Join(src, ".cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.go", ".env", filepath.Join(".cache", "cached.go")} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"directory", "symlink"} {
		t.Run(name, func(t *testing.T) {
			root := src
			if name == "symlink" {
				root = filepath.Join(parent, "checkout")
				if err := os.Symlink(src, root); err != nil {
					if runtime.GOOS == "windows" {
						t.Skipf("cannot create source symlink: %v", err)
					}
					t.Fatal(err)
				}
			}
			ref, err := Build(&IndexOptions{ExcludeDotFiles: true}, t.TempDir(), vcs.WalkFiles(root), url, rev)
			if err != nil {
				t.Fatal(err)
			}
			idx, err := ref.Open()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = idx.Close() })
			if files := idx.Files(); len(files) != 1 || files[0] != "main.go" {
				t.Errorf("indexed files = %q, want [main.go]", files)
			}
		})
	}
}

func TestReadFileRequiresIndexedName(t *testing.T) {
	src := t.TempDir()
	files := map[string]string{
		"a.txt":        "first file\n",
		"nested/m.txt": "nested file\n",
		"z.txt":        "last file\n",
		"rejected.txt": strings.Repeat("x", 3000) + "\n",
	}
	for name, content := range files {
		filename := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ref, err := Build(&IndexOptions{}, t.TempDir(), vcs.WalkFiles(src), url, rev)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	// Rejected files must not leave bytes behind in raw.dat.
	wantBytes := int64(len(files["a.txt"]) + len(files["nested/m.txt"]) + len(files["z.txt"]))
	st, err := os.Stat(filepath.Join(ref.Dir(), rawDataFilename))
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() != wantBytes {
		t.Fatalf("raw.dat size = %d, want %d", st.Size(), wantBytes)
	}
	for _, name := range idx.Files() {
		if name == "rejected.txt" {
			t.Fatal("test fixture was unexpectedly indexed")
		}
		data, err := idx.ReadFile(filepath.ToSlash(name))
		if err != nil || string(data) != files[filepath.ToSlash(name)] {
			t.Fatalf("ReadFile(%q) = %q, %v", name, data, err)
		}
	}
	for _, name := range []string{"rejected.txt", "missing.txt", "zz.txt", "nested", "../a.txt", filepath.Join(src, "a.txt")} {
		if _, err := idx.ReadFile(name); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("ReadFile(%q) error = %v, want os.ErrNotExist", name, err)
		}
	}
}

func TestRawPackAbortPreservesCommittedFiles(t *testing.T) {
	src := t.TempDir()
	// Rejected file exceeds the 64 KiB bufio buffer so abort exercises Seek+Truncate on disk.
	rejectedLarge := strings.Repeat("x", 100<<10) + "\n"
	files := map[string]string{
		"01-before.txt":       "alpha needle\n",
		"02-rejected-big.txt": rejectedLarge,
		"03-middle.txt":       "beta needle\n",
		"04-rejected-sml.txt": strings.Repeat("y", 3000) + "\n",
		"05-after.txt":        "gamma needle\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ref, err := Build(&IndexOptions{}, t.TempDir(), vcs.WalkFiles(src), url, rev)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	wantNames := []string{"01-before.txt", "03-middle.txt", "05-after.txt"}
	var wantSize int64
	for _, name := range wantNames {
		wantSize += int64(len(files[name]))
		got, err := idx.ReadFile(name)
		if err != nil || string(got) != files[name] {
			t.Fatalf("ReadFile(%q) = %q, %v; want %q", name, got, err, files[name])
		}
	}
	st, err := os.Stat(filepath.Join(ref.Dir(), rawDataFilename))
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() != wantSize {
		t.Fatalf("raw.dat size = %d, want %d", st.Size(), wantSize)
	}

	res, err := idx.Search("needle", &SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 3 {
		t.Fatalf("Search matched %d files, want 3", len(res.Matches))
	}
}

func TestReadRejectsUnsupportedFormatVersion(t *testing.T) {
	dir := t.TempDir()
	legacy := &IndexRef{
		Url:           url,
		Rev:           rev,
		dir:           dir,
		FormatVersion: 0,
	}
	if err := legacy.writeManifest(); err != nil {
		t.Fatal(err)
	}

	got, err := Read(dir)
	if err == nil {
		t.Fatal("Read() succeeded for legacy format version, want error")
	}
	if got.Dir() != dir {
		t.Errorf("Dir() = %q, want %q", got.Dir(), dir)
	}
	if got.Url != "" || got.Rev != "" {
		t.Errorf("got Url=%q Rev=%q, want blank ref so startup reaps legacy index", got.Url, got.Rev)
	}
}

func TestExcludePaths(t *testing.T) {
	src := t.TempDir()
	files := []string{
		"main.go",
		"yarn.lock",
		"build",
		"build_dir/out.txt",
		"vendor/lib.go",
		"docs/generated/api.md",
		"docs/readme.md",
		"fixtures/sample.json",
		"fixtures/keep.txt",
	}
	for _, rel := range files {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("hello world\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ref, err := Build(&IndexOptions{
		ExcludePaths: []string{"vendor/", "build/", "*.lock", "docs/generated", "fixtures/*.json"},
	}, t.TempDir(), vcs.WalkFiles(src), url, rev)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	want := []string{
		"build",
		filepath.Join("build_dir", "out.txt"),
		filepath.Join("docs", "readme.md"),
		filepath.Join("fixtures", "keep.txt"),
		"main.go",
	}
	got := idx.Files()
	if len(got) != len(want) {
		t.Fatalf("indexed files = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("indexed files = %q, want %q", got, want)
		}
	}
}

func TestSearchExcludeFileRegexp(t *testing.T) {
	src := t.TempDir()
	files := []string{
		"root.go",
		"keep.go",
		"foo/bar.go",
		"nested/foo/baz.go",
		"nested/skip.go",
	}
	for _, name := range files {
		full := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("needle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ref, err := Build(&IndexOptions{}, t.TempDir(), vcs.WalkFiles(src), url, rev)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ref.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	cases := []struct {
		name    string
		exclude string
		want    []string
	}{
		{
			name:    "anchored directory prefix at offset 0",
			exclude: `^foo/`,
			want:    []string{"keep.go", "nested/foo/baz.go", "nested/skip.go", "root.go"},
		},
		{
			name:    "exact root filename at offset 0",
			exclude: `^root\.go$`,
			want:    []string{"foo/bar.go", "keep.go", "nested/foo/baz.go", "nested/skip.go"},
		},
		{
			name:    "unanchored root filename at offset 0",
			exclude: `root\.go`,
			want:    []string{"foo/bar.go", "keep.go", "nested/foo/baz.go", "nested/skip.go"},
		},
		{
			name:    "mid-path match",
			exclude: `skip\.go$`,
			want:    []string{"foo/bar.go", "keep.go", "nested/foo/baz.go", "root.go"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := idx.Search("needle", &SearchOptions{
				ExcludeFileRegexp: tc.exclude,
			})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, fm := range res.Matches {
				got = append(got, filepath.ToSlash(fm.Filename))
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ExcludeFileRegexp=%q matched %v, want %v", tc.exclude, got, tc.want)
			}
		})
	}
}
