package digest

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// abc 的六个标准向量，取自 FIPS 180-4 / RFC 1321 的示例，
// 用来锁住「算法名 → 实现」的映射没有接错。
func TestSumKnownVectors(t *testing.T) {
	cases := []struct{ algo, want string }{
		{"md5", "900150983cd24fb0d6963f7d28e17f72"},
		{"sha1", "a9993e364706816aba3e25717850c26c9cd0d89d"},
		{"sha224", "23097d223405d8228642a477bda255b32aadbce4bda0b3f7e36c9da7"},
		{"sha256", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"sha384", "cb00753f45a35e8bb5a03d699ac65007272c32ab0eded1631a8b605a43ff5bed8086072ba1e7cc2358baeca134c825a7"},
		{"sha512", "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f"},
	}
	for _, c := range cases {
		got, err := Sum(c.algo, strings.NewReader("abc"))
		if err != nil {
			t.Fatalf("%s: %v", c.algo, err)
		}
		if got != c.want {
			t.Errorf("%s = %s, want %s", c.algo, got, c.want)
		}
	}
}

func TestSumRejectsUnknownAlgorithm(t *testing.T) {
	if _, err := Sum("md4", strings.NewReader("x")); err == nil {
		t.Fatal("md4 must not be accepted")
	}
}

// 输出格式必须与 coreutils 一致（两个空格），否则
// `md5sum a | awk '{print $1}'` 一类既有的管道写法会失效。
func TestRunUsesCoreutilsFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if e := Run("sha256", []string{path}, &out, &errOut); e != nil {
		t.Fatal(e)
	}
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  " + path + "\n"
	if out.String() != want {
		t.Fatalf("got %q\nwant %q", out.String(), want)
	}
	if errOut.Len() > 0 {
		t.Fatalf("unexpected stderr %q", errOut.String())
	}
}

// 一个文件坏掉时不能整体退出：其余文件仍要算完，同时给出非零状态。
func TestRunKeepsGoingAfterBadPath(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.txt")
	if err := os.WriteFile(good, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.txt")

	var out, errOut bytes.Buffer
	err := Run("md5", []string{missing, good}, &out, &errOut)
	if err == nil {
		t.Fatal("missing file must produce an error")
	}
	if !strings.Contains(out.String(), "900150983cd24fb0d6963f7d28e17f72  "+good) {
		t.Fatalf("the readable file must still be printed, got %q", out.String())
	}
	if !strings.Contains(errOut.String(), "missing.txt") {
		t.Fatalf("stderr must name the unreadable path, got %q", errOut.String())
	}
}

// 没有参数时读标准输入，占位名用 `-`，与 md5sum / sha256sum 对齐。
func TestRunReadsStdinWhenNoPaths(t *testing.T) {
	src := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(src, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()

	var out, errOut bytes.Buffer
	if e := Run("md5", nil, &out, &errOut); e != nil {
		t.Fatal(e)
	}
	if out.String() != "900150983cd24fb0d6963f7d28e17f72  -\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestNamesAreSortedAndMatchSupport(t *testing.T) {
	names := Names()
	if !slices.IsSorted(names) {
		t.Fatalf("Names must be sorted for stable usage text: %v", names)
	}
	if len(names) != 6 {
		t.Fatalf("expected 6 algorithms, got %v", names)
	}
	for _, n := range names {
		if !Supports(n) {
			t.Errorf("%s listed but not supported", n)
		}
	}
	if Supports("sm3") {
		t.Fatal("sm3 is not implemented")
	}
}
