package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

const vscodeEnvKey = "terminal.integrated.env.windows"

// StripJSONC 將 JSONC（含 // 單行註解、/* */ 區塊註解與尾逗號）轉為標準合法 JSON，
// 同時保留字串內容不被誤判，供標準 encoding/json 解析檢查使用。
func StripJSONC(src string) string {
	n := len(src)
	out := make([]byte, 0, n)
	inString := false
	escaped := false

	for i := 0; i < n; i++ {
		ch := src[i]
		if inString {
			out = append(out, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}

		if ch == '"' {
			inString = true
			out = append(out, ch)
			continue
		}

		// 單行註解 //...
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' && src[i] != '\r' {
				i++
			}
			if i < n {
				out = append(out, src[i])
			}
			continue
		}

		// 區塊註解 /* ... */
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' || src[i] == '\r' {
					out = append(out, src[i])
				}
				i++
			}
			if i+1 < n {
				i++ // 略過 '/'
			}
			continue
		}

		out = append(out, ch)
	}

	// 移除尾逗號（逗號後方僅有空白且緊接 } 或 ]）
	cleaned := make([]byte, 0, len(out))
	inString = false
	escaped = false
	for i := 0; i < len(out); i++ {
		ch := out[i]
		if inString {
			cleaned = append(cleaned, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			cleaned = append(cleaned, ch)
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(out) && isJSONWhitespace(out[j]) {
				j++
			}
			if j < len(out) && (out[j] == '}' || out[j] == ']') {
				continue
			}
		}
		cleaned = append(cleaned, ch)
	}
	return string(cleaned)
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// jsonObjMember 描述 JSON 物件內一個鍵值對在原文中的位元組區間
type jsonObjMember struct {
	Key        string
	KeyStart   int
	KeyEnd     int
	ValStart   int
	ValEnd     int
	ValRaw     string
}

// jsonObjectSpan 描述一個 JSON 物件 { ... } 與其所有直接成員的精確位置
type jsonObjectSpan struct {
	OpenBrace  int
	CloseBrace int
	Members    []jsonObjMember
}

// skipTrivia 略過空白與 JSONC 註解，回傳下一個有效 token 的起始索引
func skipTrivia(src string, i int) int {
	n := len(src)
	for i < n {
		ch := src[i]
		if isJSONWhitespace(ch) {
			i++
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				return n
			}
			continue
		}
		break
	}
	return i
}

// scanJSONString 從開頭引號起掃描整個 JSON 字串，回傳結尾引號後一個索引與解碼後字串
func scanJSONString(src string, start int) (end int, decoded string, err error) {
	n := len(src)
	if start >= n || src[start] != '"' {
		return 0, "", fmt.Errorf("預期字串開頭引號")
	}
	i := start + 1
	escaped := false
	for i < n {
		ch := src[i]
		if escaped {
			escaped = false
			i++
			continue
		}
		if ch == '\\' {
			escaped = true
			i++
			continue
		}
		if ch == '"' {
			raw := src[start : i+1]
			var s string
			if err := json.Unmarshal([]byte(raw), &s); err != nil {
				return 0, "", fmt.Errorf("無法解析 JSON 字串: %w", err)
			}
			return i + 1, s, nil
		}
		i++
	}
	return 0, "", fmt.Errorf("JSON 字串未正確閉合")
}

// scanJSONValue 掃描任意 JSON 值（object, array, string, number, bool, null），回傳值結尾後一個索引
func scanJSONValue(src string, start int) (int, error) {
	n := len(src)
	i := skipTrivia(src, start)
	if i >= n {
		return 0, fmt.Errorf("預期 JSON 值但已到檔案結尾")
	}
	switch src[i] {
	case '"':
		end, _, err := scanJSONString(src, i)
		return end, err
	case '{', '[':
		openCh := src[i]
		closeCh := byte('}')
		if openCh == '[' {
			closeCh = ']'
		}
		depth := 1
		i++
		for i < n && depth > 0 {
			i = skipTrivia(src, i)
			if i >= n {
				break
			}
			if src[i] == '"' {
				end, _, err := scanJSONString(src, i)
				if err != nil {
					return 0, err
				}
				i = end
				continue
			}
			if src[i] == openCh {
				depth++
			} else if src[i] == closeCh {
				depth--
			}
			i++
		}
		if depth != 0 {
			return 0, fmt.Errorf("JSON 結構未正確閉合")
		}
		return i, nil
	default:
		// primitive: true, false, null, number
		for i < n {
			ch := src[i]
			if isJSONWhitespace(ch) || ch == ',' || ch == '}' || ch == ']' || ch == '/' {
				break
			}
			i++
		}
		return i, nil
	}
}

// parseJSONObjectSpan 解析位於 openBrace 的 JSON Object 的所有直接鍵值對位置
func parseJSONObjectSpan(src string, openBrace int) (*jsonObjectSpan, error) {
	n := len(src)
	if openBrace >= n || src[openBrace] != '{' {
		return nil, fmt.Errorf("預期物件開頭 '{'")
	}
	span := &jsonObjectSpan{OpenBrace: openBrace}
	i := skipTrivia(src, openBrace+1)

	for i < n {
		if src[i] == '}' {
			span.CloseBrace = i
			return span, nil
		}
		if src[i] != '"' {
			return nil, fmt.Errorf("物件鍵必須為雙引號字串 (offset %d)", i)
		}
		keyStart := i
		keyEnd, key, err := scanJSONString(src, i)
		if err != nil {
			return nil, err
		}
		i = skipTrivia(src, keyEnd)
		if i >= n || src[i] != ':' {
			return nil, fmt.Errorf("鍵 '%s' 後方缺少冒號", key)
		}
		i = skipTrivia(src, i+1)
		valStart := i
		valEnd, err := scanJSONValue(src, valStart)
		if err != nil {
			return nil, err
		}
		span.Members = append(span.Members, jsonObjMember{
			Key:      key,
			KeyStart: keyStart,
			KeyEnd:   keyEnd,
			ValStart: valStart,
			ValEnd:   valEnd,
			ValRaw:   src[valStart:valEnd],
		})
		i = skipTrivia(src, valEnd)
		if i < n && src[i] == ',' {
			i = skipTrivia(src, i+1)
			continue
		}
		if i < n && src[i] == '}' {
			span.CloseBrace = i
			return span, nil
		}
		return nil, fmt.Errorf("物件成員 '%s' 後方缺少逗號或結束括號", key)
	}
	return nil, fmt.Errorf("JSON 物件未正確閉合")
}

// InspectVSCodeSettingsPATH 讀取 settings.json（支援 JSONC）中的 terminal.integrated.env.windows.PATH
// 回傳整合狀態與目前記錄到的 WinCMP 舊路徑（若有）
func InspectVSCodeSettingsPATH(src string, wincmpCliDir string) (IntegrationStatus, string, error) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return StatusNotIntegrated, "", nil
	}
	stripped := StripJSONC(src)
	var root map[string]any
	if err := json.Unmarshal([]byte(stripped), &root); err != nil {
		return StatusNotIntegrated, "", fmt.Errorf("settings.json 格式無法解析: %w", err)
	}
	envRaw, ok := root[vscodeEnvKey]
	if !ok || envRaw == nil {
		return StatusNotIntegrated, "", nil
	}
	envMap, ok := envRaw.(map[string]any)
	if !ok {
		return StatusNotIntegrated, "", nil
	}

	var pathVal string
	for k, v := range envMap {
		if strings.EqualFold(k, "PATH") {
			if s, ok := v.(string); ok {
				pathVal = s
			}
			break
		}
	}
	if strings.TrimSpace(pathVal) == "" {
		return StatusNotIntegrated, "", nil
	}
	return classifyPathList(pathVal, wincmpCliDir), findMatchedWinCMPPathEntry(pathVal, wincmpCliDir), nil
}

// PatchVSCodeSettingsPATH 以保留既有註解與格式的方式修補 VS Code 系 settings.json 中的
// terminal.integrated.env.windows.PATH。remove=false 為前置套用，remove=true 為乾淨移除 WinCMP 條目。
func PatchVSCodeSettingsPATH(src string, wincmpCliDir string, remove bool) (string, bool, error) {
	// 去除 UTF-8 BOM 以免解析錯位，結束時若原本有 BOM 再保留
	hasBOM := strings.HasPrefix(src, "\uFEFF")
	body := strings.TrimPrefix(src, "\uFEFF")

	lineEnding := "\n"
	if strings.Contains(body, "\r\n") {
		lineEnding = "\r\n"
	}

	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		if remove {
			return src, false, nil
		}
		pathJSON, _ := json.Marshal(buildUpdatedEnvPath("", wincmpCliDir, false))
		fresh := fmt.Sprintf("{%s  %q: {%s    \"PATH\": %s%s  }%s}%s",
			lineEnding, vscodeEnvKey, lineEnding, string(pathJSON), lineEnding, lineEnding, lineEnding)
		if hasBOM {
			fresh = "\uFEFF" + fresh
		}
		return fresh, true, nil
	}

	rootStart := skipTrivia(body, 0)
	if rootStart >= len(body) || body[rootStart] != '{' {
		return "", false, fmt.Errorf("settings.json 頂層必須為 JSON 物件")
	}

	rootSpan, err := parseJSONObjectSpan(body, rootStart)
	if err != nil {
		return "", false, err
	}

	var envMember *jsonObjMember
	for i := range rootSpan.Members {
		if rootSpan.Members[i].Key == vscodeEnvKey {
			envMember = &rootSpan.Members[i]
			break
		}
	}

	var patched string
	var changed bool

	if envMember == nil {
		if remove {
			return src, false, nil
		}
		indent := detectIndent(body, rootSpan)
		pathJSON, _ := json.Marshal(buildUpdatedEnvPath("", wincmpCliDir, false))
		block := fmt.Sprintf("%s%q: {%s%s%s\"PATH\": %s%s%s}",
			indent, vscodeEnvKey, lineEnding, indent, indent, string(pathJSON), lineEnding, indent)
		patched = insertMemberIntoObject(body, rootSpan, block, lineEnding)
		changed = true
	} else {
		if envMember.ValStart >= len(body) || body[envMember.ValStart] != '{' {
			return "", false, fmt.Errorf("%s 的值不是有效的 JSON 物件", vscodeEnvKey)
		}
		envSpan, err := parseJSONObjectSpan(body, envMember.ValStart)
		if err != nil {
			return "", false, err
		}

		var pathMember *jsonObjMember
		for i := range envSpan.Members {
			if strings.EqualFold(envSpan.Members[i].Key, "PATH") {
				pathMember = &envSpan.Members[i]
				break
			}
		}

		if pathMember == nil {
			if remove {
				return src, false, nil
			}
			innerIndent := detectNestedIndent(body, envSpan)
			pathJSON, _ := json.Marshal(buildUpdatedEnvPath("", wincmpCliDir, false))
			entry := fmt.Sprintf("%s\"PATH\": %s", innerIndent, string(pathJSON))
			patched = insertMemberIntoObject(body, envSpan, entry, lineEnding)
			changed = true
		} else {
			var oldVal string
			if err := json.Unmarshal([]byte(pathMember.ValRaw), &oldVal); err != nil {
				return "", false, fmt.Errorf("無法解析既有 PATH 字串值: %w", err)
			}
			newVal := buildUpdatedEnvPath(oldVal, wincmpCliDir, remove)
			if newVal == oldVal {
				return src, false, nil
			}
			newValJSON, _ := json.Marshal(newVal)
			patched = body[:pathMember.ValStart] + string(newValJSON) + body[pathMember.ValEnd:]
			changed = true
		}
	}

	if !changed {
		return src, false, nil
	}

	// 寫前自檢：確認修補後的結果去註解後必定是合法 JSON，防止破壞使用者 settings.json
	var verify map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(patched)), &verify); err != nil {
		return "", false, fmt.Errorf("修補後 JSONC 校驗失敗，已中止寫入以保護原檔: %w", err)
	}

	if hasBOM {
		patched = "\uFEFF" + patched
	}
	return patched, true, nil
}

// buildUpdatedEnvPath 計算新的 VS Code terminal.integrated.env.windows.PATH 字串
func buildUpdatedEnvPath(oldVal string, wincmpCliDir string, remove bool) string {
	cleanTarget := filepath.Clean(wincmpCliDir)
	parts := strings.Split(oldVal, ";")
	filtered := make([]string, 0, len(parts)+1)
	hasEnvPathPlaceholder := false

	for _, raw := range parts {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if isSameOrLegacyWinCMPCliPath(item, cleanTarget) {
			continue
		}
		if strings.EqualFold(item, "${env:PATH}") {
			if hasEnvPathPlaceholder {
				continue
			}
			hasEnvPathPlaceholder = true
		}
		filtered = append(filtered, item)
	}

	if remove {
		if len(filtered) == 0 {
			return "${env:PATH}"
		}
		return strings.Join(filtered, ";")
	}

	if !hasEnvPathPlaceholder {
		filtered = append(filtered, "${env:PATH}")
	}
	return strings.Join(append([]string{cleanTarget}, filtered...), ";")
}

// isSameOrLegacyWinCMPCliPath 判斷某 PATH 條目是否為目前的 WinCMP bin\cli 或舊位置的 WinCMP bin\cli
func isSameOrLegacyWinCMPCliPath(entry string, currentCliDir string) bool {
	cleaned := strings.TrimRight(filepath.Clean(strings.TrimSpace(entry)), `\/`)
	target := strings.TrimRight(filepath.Clean(strings.TrimSpace(currentCliDir)), `\/`)
	if strings.EqualFold(cleaned, target) {
		return true
	}
	// 判斷是否為搬家前的 WinCMP bin\cli（最後兩層為 bin\cli 且父目錄名稱含 wincmp，或存在特徵）
	lower := strings.ToLower(filepath.ToSlash(cleaned))
	if strings.HasSuffix(lower, "/wincmp/bin/cli") || strings.Contains(lower, "wincmp") && strings.HasSuffix(lower, "/bin/cli") {
		return true
	}
	return false
}

// classifyPathList 檢查以分號分隔的 PATH 清單對 wincmpCliDir 的整合狀態
func classifyPathList(pathList string, wincmpCliDir string) IntegrationStatus {
	target := strings.TrimRight(filepath.Clean(strings.TrimSpace(wincmpCliDir)), `\/`)
	hasLegacy := false
	for _, raw := range strings.Split(pathList, ";") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		cleaned := strings.TrimRight(filepath.Clean(item), `\/`)
		if strings.EqualFold(cleaned, target) {
			return StatusIntegrated
		}
		if isSameOrLegacyWinCMPCliPath(item, target) {
			hasLegacy = true
		}
	}
	if hasLegacy {
		return StatusOutdated
	}
	return StatusNotIntegrated
}

func findMatchedWinCMPPathEntry(pathList string, wincmpCliDir string) string {
	target := strings.TrimRight(filepath.Clean(strings.TrimSpace(wincmpCliDir)), `\/`)
	for _, raw := range strings.Split(pathList, ";") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if isSameOrLegacyWinCMPCliPath(item, target) {
			return item
		}
	}
	return ""
}

// detectIndent 偵測頂層物件使用的縮排（預設兩個空白）
func detectIndent(src string, span *jsonObjectSpan) string {
	if len(span.Members) > 0 {
		lineStart := strings.LastIndexByte(src[:span.Members[0].KeyStart], '\n')
		if lineStart >= 0 {
			prefix := src[lineStart+1 : span.Members[0].KeyStart]
			if strings.Trim(prefix, " \t") == "" && len(prefix) > 0 {
				return prefix
			}
		}
	}
	return "  "
}

// detectNestedIndent 偵測子物件內部的縮排
func detectNestedIndent(src string, span *jsonObjectSpan) string {
	if len(span.Members) > 0 {
		lineStart := strings.LastIndexByte(src[:span.Members[0].KeyStart], '\n')
		if lineStart >= 0 {
			prefix := src[lineStart+1 : span.Members[0].KeyStart]
			if strings.Trim(prefix, " \t") == "" && len(prefix) > 0 {
				return prefix
			}
		}
	}
	// 推導父行縮排再加兩格
	lineStart := strings.LastIndexByte(src[:span.OpenBrace], '\n')
	parentIndent := ""
	if lineStart >= 0 {
		line := src[lineStart+1 : span.OpenBrace]
		trimmedLeft := strings.TrimLeft(line, " \t")
		parentIndent = line[:len(line)-len(trimmedLeft)]
	}
	return parentIndent + "  "
}

// insertMemberIntoObject 在 JSON 物件結尾 '}' 前安全插入一個新成員（自動處理是否需補逗號）
func insertMemberIntoObject(src string, span *jsonObjectSpan, memberSnippet string, lineEnding string) string {
	if len(span.Members) == 0 {
		// 空物件 {}
		closingLineStart := strings.LastIndexByte(src[:span.CloseBrace], '\n')
		closingIndent := ""
		if closingLineStart >= 0 {
			prefix := src[closingLineStart+1 : span.CloseBrace]
			if strings.Trim(prefix, " \t") == "" {
				closingIndent = prefix
			}
		}
		return src[:span.OpenBrace+1] + lineEnding + memberSnippet + lineEnding + closingIndent + src[span.CloseBrace:]
	}

	last := span.Members[len(span.Members)-1]
	afterLast := skipTrivia(src, last.ValEnd)
	hasTrailingComma := afterLast < span.CloseBrace && src[afterLast] == ','

	// 在最後一個成員的值（或其尾逗號）之後插入，確保不截斷同行註解
	insertPos := last.ValEnd
	needComma := !hasTrailingComma
	if hasTrailingComma {
		insertPos = afterLast + 1
	}

	// 若緊接在同一行有尾隨註解（例如 // comment），移動到行尾後再插入
	nextNL := strings.IndexByte(src[insertPos:span.CloseBrace], '\n')
	var prefix, suffix string
	if needComma {
		// 逗號必須插在值後面（行尾註解之前！）
		prefix = src[:last.ValEnd] + ","
		if nextNL >= 0 {
			eol := insertPos + nextNL + 1
			prefix += src[last.ValEnd:eol]
			suffix = src[eol:]
		} else {
			prefix += lineEnding
			suffix = src[last.ValEnd:]
		}
		return prefix + memberSnippet + lineEnding + suffix
	}

	if nextNL >= 0 {
		eol := insertPos + nextNL + 1
		return src[:eol] + memberSnippet + lineEnding + src[eol:]
	}
	return src[:insertPos] + lineEnding + memberSnippet + lineEnding + src[insertPos:]
}
