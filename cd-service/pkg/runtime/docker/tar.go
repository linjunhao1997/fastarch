package docker

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxBuildContext 限制构建上下文大小，避免误把大目录打包上传。
const maxBuildContext = 200 << 20

// tarContext 把构建上下文目录打成 tar；dockerfile 指定 Dockerfile 文件名
// （默认 Dockerfile），必须是上下文根下的相对路径。
//
// 返回定长 Reader（Content-Length 明确），不用 io.Pipe 边打边发：
// 流式发送一旦引擎提前关连接，客户端只能看到 unexpected EOF，真正原因丢失。
func tarContext(dir, dockerfile string) (io.Reader, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("build context: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("build context is not a directory: %s", dir)
	}
	name := dockerfile
	if name == "" {
		name = "Dockerfile"
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		return nil, fmt.Errorf("dockerfile %s not found in context: %w", name, err)
	}

	buf := &bytes.Buffer{}
	if err := writeContext(buf, dir); err != nil {
		return nil, fmt.Errorf("build context: %w", err)
	}
	return bytes.NewReader(buf.Bytes()), nil
}

func writeContext(w io.Writer, dir string) error {
	tw := tar.NewWriter(w)
	defer tw.Close()

	var total int64
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, ".git") {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		total += info.Size()
		if total > maxBuildContext {
			return fmt.Errorf("build context exceeds %d bytes", maxBuildContext)
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = rel
		hdr.Uid, hdr.Gid = 0, 0
		hdr.Uname, hdr.Gname = "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	return err
}
