package database

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	maxSQLBytes       = 1 << 20
	defaultSQLRows    = 500
	defaultSQLTimeout = 30_000
	maxSQLTimeout     = 60_000
)

var allowedSQLRowCounts = map[int]bool{100: true, 500: true, 1000: true, 5000: true}

func normalizeSQLRequest(request *SQLRequest) error {
	request.Database = strings.TrimSpace(request.Database)
	request.SQL = strings.TrimSpace(request.SQL)
	if request.Database == "" {
		return fmt.Errorf("%w: 必须指定数据库", ErrInvalidInput)
	}
	if request.SQL == "" || len(request.SQL) > maxSQLBytes {
		return fmt.Errorf("%w: SQL 文本应为 1 字节到 1 MiB", ErrInvalidInput)
	}
	if request.MaxRows == 0 {
		request.MaxRows = defaultSQLRows
	}
	if !allowedSQLRowCounts[request.MaxRows] {
		return fmt.Errorf("%w: SQL 结果行数只能选择 100、500、1000 或 5000", ErrInvalidInput)
	}
	if request.TimeoutMS == 0 {
		request.TimeoutMS = defaultSQLTimeout
	}
	if request.TimeoutMS < 1000 || request.TimeoutMS > maxSQLTimeout {
		return fmt.Errorf("%w: SQL 超时必须在 1 到 60 秒之间", ErrInvalidInput)
	}
	count, err := sqlStatementCount(request.SQL)
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("%w: 首版 SQL 控制台一次只能执行一条语句", ErrInvalidInput)
	}
	request.SQL = strings.TrimSpace(request.SQL)
	request.SQL = strings.TrimSuffix(request.SQL, ";")
	request.SQL = strings.TrimSpace(request.SQL)
	return nil
}

func sqlStatementCount(sql string) (int, error) {
	statements := 0
	hasContent := false
	for index := 0; index < len(sql); {
		current := sql[index]
		if isSQLSpace(current) {
			index++
			continue
		}
		if current == '-' && index+1 < len(sql) && sql[index+1] == '-' {
			index = skipLineComment(sql, index+2)
			continue
		}
		if current == '#' {
			index = skipLineComment(sql, index+1)
			continue
		}
		if current == '/' && index+1 < len(sql) && sql[index+1] == '*' {
			next, err := skipBlockComment(sql, index+2)
			if err != nil {
				return 0, err
			}
			index = next
			continue
		}
		if current == ';' {
			if hasContent {
				statements++
				hasContent = false
			}
			index++
			continue
		}
		if current == '\'' || current == '"' || current == '`' {
			next, err := skipQuotedSQL(sql, index, current)
			if err != nil {
				return 0, err
			}
			index = next
			hasContent = true
			continue
		}
		if current == '$' {
			if delimiter := dollarQuoteDelimiter(sql[index:]); delimiter != "" {
				end := strings.Index(sql[index+len(delimiter):], delimiter)
				if end < 0 {
					return 0, fmt.Errorf("%w: SQL 字符串未闭合", ErrInvalidInput)
				}
				index += len(delimiter) + end + len(delimiter)
				hasContent = true
				continue
			}
		}
		hasContent = true
		index++
	}
	if hasContent {
		statements++
	}
	return statements, nil
}

func firstSQLKeyword(sql string) string {
	for index := 0; index < len(sql); {
		if isSQLSpace(sql[index]) {
			index++
			continue
		}
		if sql[index] == '-' && index+1 < len(sql) && sql[index+1] == '-' {
			index = skipLineComment(sql, index+2)
			continue
		}
		if sql[index] == '#' {
			index = skipLineComment(sql, index+1)
			continue
		}
		if sql[index] == '/' && index+1 < len(sql) && sql[index+1] == '*' {
			next, err := skipBlockComment(sql, index+2)
			if err != nil {
				return ""
			}
			index = next
			continue
		}
		start := index
		for index < len(sql) {
			r := rune(sql[index])
			if !unicode.IsLetter(r) && r != '_' {
				break
			}
			index++
		}
		return strings.ToUpper(sql[start:index])
	}
	return ""
}

func isReadOnlySQLCommand(command string) bool {
	switch command {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "VALUES", "TABLE":
		return true
	default:
		return false
	}
}

func isSQLSpace(value byte) bool {
	return value == ' ' || value == '\t' || value == '\n' || value == '\r' || value == '\f'
}

func skipLineComment(sql string, index int) int {
	for index < len(sql) && sql[index] != '\n' {
		index++
	}
	return index
}

func skipBlockComment(sql string, index int) (int, error) {
	depth := 1
	for index < len(sql) {
		if index+1 < len(sql) && sql[index] == '/' && sql[index+1] == '*' {
			depth++
			index += 2
			continue
		}
		if index+1 < len(sql) && sql[index] == '*' && sql[index+1] == '/' {
			depth--
			index += 2
			if depth == 0 {
				return index, nil
			}
			continue
		}
		index++
	}
	return 0, fmt.Errorf("%w: SQL 注释未闭合", ErrInvalidInput)
}

func skipQuotedSQL(sql string, index int, quote byte) (int, error) {
	index++
	for index < len(sql) {
		if sql[index] == '\\' && quote != '`' {
			index += 2
			continue
		}
		if sql[index] == quote {
			if index+1 < len(sql) && sql[index+1] == quote {
				index += 2
				continue
			}
			return index + 1, nil
		}
		index++
	}
	return 0, fmt.Errorf("%w: SQL 字符串未闭合", ErrInvalidInput)
}

func dollarQuoteDelimiter(sql string) string {
	if len(sql) < 2 || sql[0] != '$' {
		return ""
	}
	end := strings.IndexByte(sql[1:], '$')
	if end < 0 {
		return ""
	}
	tag := sql[1 : end+1]
	for _, character := range tag {
		if !unicode.IsLetter(character) && !unicode.IsDigit(character) && character != '_' {
			return ""
		}
	}
	return sql[:end+2]
}
