package scan

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

// Windowsの syscall.ENOTDIR は ERROR_PATH_NOT_FOUND と同じ値なので区別する。
var errNotDirectory = errors.New("フォルダーではありません")

func directoryAbsent(err error) bool {
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// 列挙途中の消失や接続不能（ERROR_BAD_NETPATH）も Go では ErrNotExist になり得る。
	e, ok := errors.AsType[*fs.PathError](err)
	return (!ok || e.Op == "open") && !errors.Is(err, syscall.Errno(53))
}

func directoryStage(err error) string {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		switch e.Op {
		case "open":
			return "open_directory"
		case "check_directory":
			return "check_directory"
		}
	}
	return "read_directory"
}

func (r *Report) addPathIssue(code, stage, source string, err error) {
	action := map[string]string{
		"open_directory":  "探索先を開けませんでした",
		"check_directory": "探索先がフォルダーか確認できませんでした",
		"read_directory":  "探索先を列挙できませんでした",
		"check_candidate": "候補のファイルを確認できませんでした",
		"resolve_target":  "候補の実体を確認できませんでした",
		"read_shim":       "Scoop shimの参照情報を読み取れませんでした",
	}[stage]
	d := PathDiagnostic{Stage: stage}
	// Goが互換用に定義した疑似エラー番号はWindowsの番号として出さない。
	if n, ok := errors.AsType[syscall.Errno](err); ok && n > 0 && n <= 65535 {
		d.OSError = uint32(n)
	}
	var cause string
	switch {
	case errors.Is(err, fs.ErrPermission):
		d.Reason, cause = "access_denied", "アクセス拒否"
	case d.OSError == 32:
		d.Reason, cause = "sharing_violation", "共有違反"
	case errors.Is(err, errNotDirectory) || d.OSError == 267:
		d.Reason, cause = "not_directory", "フォルダー以外の項目"
	case errors.Is(err, fs.ErrNotExist) && d.OSError != 53:
		d.Reason, cause = "not_found", "参照先が見つかりません"
	case errors.Is(err, fs.ErrInvalid):
		d.Reason, cause = "invalid_target", "対象の種類または参照が不正"
	default:
		d.Reason, cause = "io_error", "読み取りエラー"
	}
	if d.OSError != 0 {
		cause += fmt.Sprintf("、Windows エラー %d", d.OSError)
	}
	message := action + "（" + cause + "）。"
	if d.Reason == "access_denied" {
		message += "自動で権限を上げて再実行せず、未確認の範囲を残してください。"
	}
	r.Status = "incomplete"
	r.Issues = append(r.Issues, Issue{Code: code, Message: message, Source: source, PathDiagnostic: d})
}
