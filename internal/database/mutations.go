package database

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

const maxMutationRows = 100

type mutationKind string

const (
	mutationInsert mutationKind = "insert"
	mutationUpdate mutationKind = "update"
	mutationDelete mutationKind = "delete"
)

func normalizeRowMutationRequest(kind mutationKind, info TableInfo, request *RowMutationRequest) error {
	if len(request.Rows) == 0 {
		return fmt.Errorf("%w: 至少提交一行", ErrInvalidInput)
	}
	if len(request.Rows) > maxMutationRows {
		return fmt.Errorf("%w: 单次最多写入 100 行", ErrLimitExceeded)
	}
	if !validRevision(request.ExpectedRevision) {
		return fmt.Errorf("%w: 缺少有效的表结构版本", ErrSchemaConflict)
	}
	columns := make(map[string]ColumnInfo, len(info.Columns))
	for _, column := range info.Columns {
		columns[column.Name] = column
	}
	keyColumns := rowKeyColumns(info)
	if (kind == mutationUpdate || kind == mutationDelete) && len(keyColumns) == 0 {
		return fmt.Errorf("%w: 当前表没有可用于安全写入的主键或唯一键", ErrInvalidInput)
	}
	keySet := make(map[string]bool, len(keyColumns))
	for _, name := range keyColumns {
		keySet[name] = true
	}
	for rowIndex, row := range request.Rows {
		if kind != mutationInsert {
			if len(row.Key) != len(keyColumns) || !validRevision(row.ExpectedRowVersion) {
				return fmt.Errorf("%w: 第 %d 行缺少稳定行标识或版本", ErrInvalidInput, rowIndex+1)
			}
			for _, name := range keyColumns {
				value, ok := row.Key[name]
				if !ok || value == nil || !validMutationValue(columns[name], value) {
					return fmt.Errorf("%w: 第 %d 行的行标识无效", ErrInvalidInput, rowIndex+1)
				}
			}
			for name := range row.Key {
				if !keySet[name] {
					return fmt.Errorf("%w: 第 %d 行包含未知行标识字段", ErrInvalidInput, rowIndex+1)
				}
			}
		}
		if kind == mutationDelete {
			if len(row.Values) != 0 {
				return fmt.Errorf("%w: 删除请求不能包含字段值", ErrInvalidInput)
			}
			continue
		}
		if kind == mutationUpdate && len(row.Values) == 0 {
			return fmt.Errorf("%w: 第 %d 行没有要修改的字段", ErrInvalidInput, rowIndex+1)
		}
		for name, value := range row.Values {
			column, ok := columns[name]
			if !ok {
				return fmt.Errorf("%w: 第 %d 行包含未知字段", ErrInvalidInput, rowIndex+1)
			}
			if column.Generated {
				return fmt.Errorf("%w: 生成列不能写入", ErrInvalidInput)
			}
			if kind == mutationUpdate && keySet[name] {
				return fmt.Errorf("%w: 首版不支持修改主键或唯一行标识字段", ErrInvalidInput)
			}
			if !validMutationValue(column, value) {
				return fmt.Errorf("%w: 第 %d 行字段 %s 的值类型或长度无效", ErrInvalidInput, rowIndex+1, name)
			}
		}
	}
	return nil
}

func normalizeRowBatchMutationRequest(info TableInfo, request *RowBatchMutationRequest) error {
	total := len(request.Updates) + len(request.Inserts)
	if total == 0 {
		return fmt.Errorf("%w: 至少提交一行", ErrInvalidInput)
	}
	if total > maxMutationRows {
		return fmt.Errorf("%w: 单次最多写入 100 行", ErrLimitExceeded)
	}
	if len(request.Updates) > 0 {
		updateRequest := RowMutationRequest{Object: request.Object, ExpectedRevision: request.ExpectedRevision, Rows: request.Updates}
		if err := normalizeRowMutationRequest(mutationUpdate, info, &updateRequest); err != nil {
			return err
		}
	}
	if len(request.Inserts) > 0 {
		insertRequest := RowMutationRequest{Object: request.Object, ExpectedRevision: request.ExpectedRevision, Rows: request.Inserts}
		if err := normalizeRowMutationRequest(mutationInsert, info, &insertRequest); err != nil {
			return err
		}
	}
	return nil
}

func buildBatchMutationPreview(driver string, info TableInfo, request RowBatchMutationRequest) (RowMutationPreview, error) {
	preview := RowMutationPreview{Statements: make([]MutationSQLStatement, 0, len(request.Updates)+len(request.Inserts))}
	if len(request.Updates) > 0 {
		updates, err := buildUpdateMutationPreview(driver, info, request.Updates)
		if err != nil {
			return RowMutationPreview{}, err
		}
		preview.Statements = append(preview.Statements, updates.Statements...)
		preview.RowCount += updates.RowCount
		preview.FieldCount += updates.FieldCount
	}
	if len(request.Inserts) > 0 {
		inserts, err := buildInsertMutationPreview(driver, info, request.Inserts)
		if err != nil {
			return RowMutationPreview{}, err
		}
		offset := len(preview.Statements)
		for index := range inserts.Statements {
			inserts.Statements[index].Index += offset
		}
		preview.Statements = append(preview.Statements, inserts.Statements...)
		preview.RowCount += inserts.RowCount
		preview.FieldCount += inserts.FieldCount
	}
	return preview, nil
}

func rowMutationDigest(kind mutationKind, request RowMutationRequest, statements []MutationSQLStatement) string {
	raw, _ := json.Marshal(struct {
		Kind             mutationKind           `json:"kind"`
		Object           TableRef               `json:"object"`
		ExpectedRevision string                 `json:"expected_revision"`
		Rows             []RowMutation          `json:"rows"`
		Statements       []MutationSQLStatement `json:"statements"`
	}{kind, request.Object, request.ExpectedRevision, request.Rows, statements})
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("sha256:%x", sum)
}

func batchMutationDigest(request RowBatchMutationRequest, statements []MutationSQLStatement) string {
	raw, _ := json.Marshal(struct {
		Object           TableRef               `json:"object"`
		ExpectedRevision string                 `json:"expected_revision"`
		Updates          []RowMutation          `json:"updates"`
		Inserts          []RowMutation          `json:"inserts"`
		Statements       []MutationSQLStatement `json:"statements"`
	}{request.Object, request.ExpectedRevision, request.Updates, request.Inserts, statements})
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("sha256:%x", sum)
}

func verifyRowMutationDigest(kind mutationKind, request RowMutationRequest, statements []MutationSQLStatement) error {
	if request.MutationDigest == "" || request.MutationDigest != rowMutationDigest(kind, request, statements) {
		return fmt.Errorf("%w: 请重新查看 SQL 预览后再执行", ErrMutationPreviewRequired)
	}
	return nil
}

func verifyBatchMutationDigest(request RowBatchMutationRequest, statements []MutationSQLStatement) error {
	if request.MutationDigest == "" || request.MutationDigest != batchMutationDigest(request, statements) {
		return fmt.Errorf("%w: 请重新查看 SQL 预览后再执行", ErrMutationPreviewRequired)
	}
	return nil
}

func validRevision(value string) bool {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	for _, character := range value[len("sha256:"):] {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}

func validMutationValue(column ColumnInfo, value any) bool {
	if value == nil {
		return column.Nullable
	}
	if column.TypeClass == "json" {
		raw, err := json.Marshal(value)
		return err == nil && len(raw) <= 1<<20
	}
	switch typed := value.(type) {
	case string:
		return len(typed) <= 1<<20
	case bool, json.Number, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case map[string]any:
		if column.TypeClass == "binary" {
			kind, _ := typed["kind"].(string)
			_, hasBase64 := typed["base64"].(string)
			return kind == "binary" && hasBase64
		}
	}
	return false
}
