package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type searchDirectory struct {
	coverage SearchPath
	files    map[string]string
}

func (s *scanner) resolve(names []string) {
	extensions := []string{".ps1"}
	for _, ext := range strings.Split(os.Getenv("PATHEXT"), ";") {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" || slices.Contains(extensions, ext) {
			continue
		}
		if !strings.HasPrefix(ext, ".") || !ValidCommandName("x"+ext) || strings.Contains(ext[1:], ".") {
			s.report.AddIssue("invalid_pathext", "PATHEXTに未対応の拡張子指定があります。", "PATHEXT")
			continue
		}
		extensions = append(extensions, ext)
	}
	s.report.Coverage.Extensions = extensions
	var directories []searchDirectory
	seen := map[string]bool{}
	for i, path := range strings.Split(os.Getenv("PATH"), ";") {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if path == "~" || strings.HasPrefix(path, `~\`) {
			home, err := os.UserHomeDir()
			if err != nil {
				s.report.AddIssue("invalid_search_path", "PATHの利用者フォルダー指定を解決できませんでした。", "PATH")
				continue
			}
			path = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), `\`))
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			s.report.AddIssue("invalid_search_path", "PATHの探索先を絶対パスにできませんでした。", "PATH")
			continue
		}
		key := strings.ToLower(absolute)
		if seen[key] {
			continue
		}
		seen[key] = true
		d := searchDirectory{coverage: SearchPath{Path: absolute, Priority: i + 1, Status: "complete"}, files: map[string]string{}}
		entries, err := s.readDir(absolute)
		switch {
		case directoryAbsent(err):
			d.coverage.Status = "absent"
		case err != nil:
			d.coverage.Status = "incomplete"
			s.report.addPathIssue("unreadable_search_path", directoryStage(err), absolute, err)
		default:
			for _, entry := range entries {
				if !entry.IsDir() {
					d.files[strings.ToLower(entry.Name())] = entry.Name()
				}
			}
		}
		s.report.Coverage.SearchPaths = append(s.report.Coverage.SearchPaths, d.coverage)
		directories = append(directories, d)
	}
	firstUnread := s.report.Coverage.FirstUnreadPriority()
	for _, name := range names {
		c := Command{Name: name, Status: "not_found", Candidates: []Candidate{}, PackageIDs: []string{}, VersionReason: "PATHから実行ファイルを確認できませんでした。", InvocationStatus: "not_tested"}
		commandName := name
		ext := strings.ToLower(filepath.Ext(name))
		explicitExtIndex := slices.Index(extensions, ext)
		fileNames := []string{}
		if explicitExtIndex >= 0 {
			fileNames = append(fileNames, name)
			commandName = strings.TrimSuffix(name, ext)
		} else {
			for _, extension := range extensions {
				fileNames = append(fileNames, name+extension)
			}
		}
		for _, b := range s.bins {
			if b.name == commandName {
				c.PackageIDs = append(c.PackageIDs, b.packageID)
			}
		}
		c.PackageIDs = normalizedNames(c.PackageIDs)
		for _, directory := range directories {
			for ei, fileName := range fileNames {
				actualName, ok := directory.files[fileName]
				if !ok {
					continue
				}
				path := filepath.Join(directory.coverage.Path, actualName)
				extensionPriority := ei + 1
				if explicitExtIndex >= 0 {
					extensionPriority = explicitExtIndex + 1
				}
				candidate := Candidate{Path: path, Priority: len(c.Candidates) + 1, PathPriority: directory.coverage.Priority, ExtensionPriority: extensionPriority, Resolution: "unknown", PackageIDs: []string{}}
				s.resolveCandidate(&candidate, commandName)
				c.Candidates = append(c.Candidates, candidate)
			}
		}
		if len(c.Candidates) > 0 {
			c.Status = "resolved"
			first := c.Candidates[0]
			c.PriorityUnconfirmed = firstUnread != 0 && firstUnread < first.PathPriority
			if !c.PriorityUnconfirmed {
				c.PreferredPath, c.ActualPath = &first.Path, first.ActualPath
				c.VersionReason = "優先する候補の導入版を示すローカル情報がありません。"
			}
			if !c.PriorityUnconfirmed && len(first.PackageIDs) == 1 {
				for _, p := range s.report.Packages {
					if p.ID == first.PackageIDs[0] {
						c.Version, c.VersionSource, c.VersionReason = p.Version, p.VersionSource, p.VersionReason
					}
				}
			}
		} else if s.report.Coverage.CommandSelection == "explicit" && s.report.Status != "incomplete" {
			s.report.Status = "missing"
		}
		if c.PriorityUnconfirmed {
			c.VersionReason = "先に調べるPATHに未読の場所があるため、優先する候補と導入版は未確認です。"
			if s.report.Coverage.PathOnly() {
				c.VersionReason += "導入台帳は調べていません。"
			}
		} else if s.report.Coverage.PathOnly() {
			c.VersionReason = "PATHのみの調査では導入台帳を読まないため、導入元と導入版は未確認です。"
		}
		s.report.Commands = append(s.report.Commands, c)
	}
}

func (s *scanner) resolveCandidate(c *Candidate, name string) {
	path := c.Path
	if err := checkRegular(path); err != nil {
		s.report.addPathIssue("unavailable_command_target", "check_candidate", path, err)
		return
	}
	if s.report.Coverage.PathOnly() {
		// 存在と通常ファイルであることだけを確認し、shim本文や導入情報は読まない。
		c.Resolution = "not_checked"
		return
	}
	actual, err := resolvedPath(path)
	if err != nil {
		s.report.addPathIssue("unavailable_command_target", "resolve_target", path, err)
		return
	}
	isShim := false
	for _, root := range s.report.Coverage.ScoopRoots {
		if samePath(filepath.Dir(path), filepath.Join(root.Path, "shims")) {
			isShim = true
			break
		}
	}
	if isShim {
		if !strings.EqualFold(filepath.Ext(path), ".exe") {
			s.report.AddIssue("unsupported_shim", "このScoop shimの形式には対応していないため、参照先と導入版は未確認です。", path)
			return
		}
		source := strings.TrimSuffix(path, filepath.Ext(path)) + ".shim"
		data, err := s.readFile(source)
		if err != nil {
			s.report.addPathIssue("unreadable_shim", "read_shim", source, err)
			return
		}
		target, err := shimTarget(data)
		if err != nil {
			s.report.AddIssue("unsupported_shim", "Scoop shimの参照情報が未対応の形式です。", source)
			return
		}
		actual, err = physicalPath(target)
		if err != nil {
			s.report.addPathIssue("unavailable_command_target", "resolve_target", c.Path, err)
			return
		}
	}
	c.ActualPath, c.Resolution = &actual, "direct"
	if isShim {
		c.Resolution = "scoop_shim"
	}
	for _, b := range s.bins {
		if b.name != name {
			continue
		}
		if target, err := physicalPath(b.target); err == nil && samePath(target, actual) {
			c.PackageIDs = append(c.PackageIDs, b.packageID)
		}
	}
	c.PackageIDs = normalizedNames(c.PackageIDs)
}

func shimTarget(data []byte) (string, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	target := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "args = ") {
			continue
		}
		if target != "" || !strings.HasPrefix(line, `path = "`) || !strings.HasSuffix(line, `"`) {
			return "", fs.ErrInvalid
		}
		target = strings.TrimSuffix(strings.TrimPrefix(line, `path = "`), `"`)
		if !filepath.IsAbs(target) || strings.ContainsAny(target, "\"\x00\r\n") {
			return "", fs.ErrInvalid
		}
	}
	if target == "" {
		return "", fs.ErrInvalid
	}
	return target, nil
}
