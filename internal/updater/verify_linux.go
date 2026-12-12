//go:build linux

package updater

import (
	"errors"
	"fmt"
	"io"
	"os"
)

func verifyExecutable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("读取文件头失败: %w", err)
	}
	if string(magic[:]) != "\x7fELF" {
		return errors.New("下载的文件不是有效的 Linux ELF 可执行程序")
	}
	return nil
}
