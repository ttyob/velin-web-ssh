//go:build !database

package database

import "context"

func featureStatus() Status {
	return Status{
		Available: false,
		Reason:    "当前服务端未安装数据库工作台可选组件",
	}
}

func driverCatalog() []DriverInfo {
	return []DriverInfo{
		{Name: "mysql", Family: "MySQL/MariaDB", AdapterVersion: "1"},
		{Name: "postgres", Family: "PostgreSQL", AdapterVersion: "1"},
	}
}

func (m *Manager) runProbe(context.Context, string, ConnectionInput) (TestResult, error) {
	return TestResult{}, featureDependencyError()
}

func (m *Manager) runListDatabases(context.Context, string, ConnectionInput) ([]string, error) {
	return nil, featureDependencyError()
}

func (m *Manager) runListObjects(context.Context, string, ConnectionInput, string, []string, string) ([]ObjectInfo, error) {
	return nil, featureDependencyError()
}

func (m *Manager) runDescribeTable(context.Context, string, ConnectionInput, string, string) (TableInfo, error) {
	return TableInfo{}, featureDependencyError()
}

func (m *Manager) runQueryRows(context.Context, string, ConnectionInput, TableInfo, QueryRowsRequest) (rowQueryData, error) {
	return rowQueryData{}, featureDependencyError()
}

func (m *Manager) runMutateRows(context.Context, string, ConnectionInput, mutationKind, TableInfo, RowMutationRequest) (int64, error) {
	return 0, featureDependencyError()
}

func (m *Manager) runBatchMutateRows(context.Context, string, ConnectionInput, TableInfo, RowBatchMutationRequest) (int64, error) {
	return 0, featureDependencyError()
}

func buildUpdateMutationPreview(string, TableInfo, []RowMutation) (RowMutationPreview, error) {
	return RowMutationPreview{}, featureDependencyError()
}

func buildInsertMutationPreview(string, TableInfo, []RowMutation) (RowMutationPreview, error) {
	return RowMutationPreview{}, featureDependencyError()
}

func (m *Manager) runSQL(context.Context, string, ConnectionInput, SQLRequest, bool) (SQLResult, error) {
	return SQLResult{}, featureDependencyError()
}

func buildSchemaPlan(string, TableInfo, SchemaChangeRequest) ([]DDLStatement, string, []string, error) {
	return nil, "", nil, featureDependencyError()
}

func (m *Manager) applySchemaPlan(context.Context, string, ConnectionInput, string, TableInfo, SchemaPreview) (SchemaApplyResult, error) {
	return SchemaApplyResult{}, featureDependencyError()
}
