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
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("读取文件头失败: %w", err)
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return errors.New("下载的文件不是有效的 Windows 可执行程序（缺少 MZ 头）")
	}
	return nil
}
