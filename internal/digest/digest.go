// Package digest 提供 grit hash 的摘要计算：跨 shell、跨平台输出完全一致。
//
// oxidizer 的 md5 / sha1 / sha2 / sha5 是直接转发给 md5sum.exe 之类
// coreutils 单文件工具（addons/utils_files.ps1:157-160），Windows 上必须
// 额外装 coreutils，Linux 与 macOS 上命令名又不同（md5 / md5sum、
// shasum -a 256 / sha256sum）。把口径收进二进制后，四个命令名在
// bash / zsh / pwsh 下给出同样的输出，也不依赖外部程序。
package digest

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"sort"
	"strings"
)

// factory 是一个算法的构造函数。
type factory func() hash.Hash

var algorithms = map[string]factory{
	"md5":    md5.New,
	"sha1":   sha1.New,
	"sha224": sha256.New224,
	"sha256": sha256.New,
	"sha384": sha512.New384,
	"sha512": sha512.New,
}

// Names 返回受支持的算法名，已排序，供 usage 与补全使用。
func Names() []string {
	out := make([]string, 0, len(algorithms))
	for name := range algorithms {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Supports 报告算法名是否受支持。
func Supports(name string) bool {
	_, ok := algorithms[name]
	return ok
}

// Sum 计算一段字节流的十六进制摘要。
func Sum(algo string, r io.Reader) (string, error) {
	f, ok := algorithms[algo]
	if !ok {
		return "", fmt.Errorf("unsupported algorithm %q; supported: %s", algo, strings.Join(Names(), ", "))
	}
	h := f()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Run 按 coreutils 的输出格式打印每个文件的摘要：`<hex>  <name>`（两个空格）。
//
// 没有给出文件时读标准输入，占位名用 `-`，与 md5sum / sha256sum 一致，
// 这样 `grit hash md5 < a.tar.gz | awk '{print $1}'` 这类管道写法不用改。
// 某个文件读不了（不存在、是目录）时把错误打到 err 并继续处理其余文件，
// 最后返回错误让调用方给出非零退出码——这与 coreutils 的行为一致，
// 中途退出会让用户以为只有前面几个文件算过。
func Run(algo string, paths []string, out, err io.Writer) error {
	if !Supports(algo) {
		return fmt.Errorf("unsupported algorithm %q; supported: %s", algo, strings.Join(Names(), ", "))
	}
	if len(paths) == 0 {
		sum, e := Sum(algo, os.Stdin)
		if e != nil {
			return e
		}
		fmt.Fprintf(out, "%s  -\n", sum)
		return nil
	}

	var firstErr error
	for _, p := range paths {
		sum, e := fileSum(algo, p)
		if e != nil {
			fmt.Fprintf(err, "grit hash: %s: %v\n", p, e)
			if firstErr == nil {
				firstErr = e
			}
			continue
		}
		fmt.Fprintf(out, "%s  %s\n", sum, p)
	}
	return firstErr
}

func fileSum(algo, path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	return Sum(algo, f)
}
