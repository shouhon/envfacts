package scan

import (
	"os"
	"slices"
	"strings"
	"syscall"
)

// os.ReadDir の GENERIC_READ は列挙に不要な拡張属性の読み取りも要求する。
// ジャンクションも元の名前のまま、現在の権限で一覧だけを開く。
func readDirectory(path string) ([]os.DirEntry, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	// BACKUP_SEMANTICS はディレクトリを開くための指定。特権の有効化は行わない。
	h, err := syscall.CreateFile(name, syscall.FILE_LIST_DIRECTORY, share, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err == syscall.Errno(206) { // ERROR_FILENAME_EXCED_RANGE。長いパスの補正は標準処理に任せる。
		return os.ReadDir(path)
	}
	if err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND || err == syscall.ERROR_PATH_NOT_FOUND {
			// リンク自体がある場合、参照先を開けないことをPATHの不存在にしない。
			_, attrErr := syscall.GetFileAttributes(name)
			if attrErr == nil {
				return nil, &os.PathError{Op: "check_directory", Path: path, Err: err}
			}
			err = attrErr
		}
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	dir := os.NewFile(uintptr(h), path)
	defer dir.Close()
	// 通常ファイルでも ReadDir が空の一覧を返す場合がある。開いた対象で種類を確認する。
	info, err := dir.Stat()
	if err != nil {
		return nil, &os.PathError{Op: "check_directory", Path: path, Err: err}
	}
	if !info.IsDir() {
		return nil, &os.PathError{Op: "check_directory", Path: path, Err: errNotDirectory}
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	// 大文字小文字だけ異なる項目の扱いを os.ReadDir と揃える。
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}
