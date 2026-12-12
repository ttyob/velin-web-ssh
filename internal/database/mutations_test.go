package database

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeRowMutationRequestRequiresStableKeyAndVersion(t *testing.T) {
	revision := "sha256:" + strings.Repeat("a", 64)
	info := TableInfo{
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}, {Name: "generated_value", TypeClass: "string", Generated: true}},
	}
	for name, testCase := range map[string]struct {
		kind    mutationKind
		request RowMutationRequest
	}{
		"missing revision": {kind: mutationInsert, request: RowMutationRequest{Rows: []RowMutation{{Values: map[string]any{"status": "active"}}}}},
		"missing key":      {kind: mutationUpdate, request: RowMutationRequest{ExpectedRevision: revision, Rows: []RowMutation{{Values: map[string]any{"status": "active"}}}}},
		"missing version":  {kind: mutationUpdate, request: RowMutationRequest{ExpectedRevision: revision, Rows: []RowMutation{{Key: map[string]any{"id": "1"}, Values: map[string]any{"status": "active"}}}}},
		"generated":        {kind: mutationInsert, request: RowMutationRequest{ExpectedRevision: revision, Rows: []RowMutation{{Values: map[string]any{"generated_value": "no"}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := normalizeRowMutationRequest(testCase.kind, info, &testCase.request); !errors.Is(err, ErrInvalidInput) && !errors.Is(err, ErrSchemaConflict) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestValidRevisionRejectsMalformedValues(t *testing.T) {
	valid := "sha256:" + strings.Repeat("a", 64)
	if !validRevision(valid) {
		t.Fatal("valid revision rejected")
	}
	for _, value := range []string{"", "sha256:abc", strings.Repeat("a", 64), "sha256:" + strings.Repeat("z", 64)} {
		if validRevision(value) {
			t.Fatalf("malformed revision accepted: %q", value)
		}
	}
}

func TestNormalizeRowBatchMutationRequestValidatesBothOperationSets(t *testing.T) {
	revision := "sha256:" + strings.Repeat("a", 64)
	info := TableInfo{
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}},
		Indexes: []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}},
	}
	request := RowBatchMutationRequest{
		ExpectedRevision: revision,
		Updates:          []RowMutation{{Key: map[string]any{"id": "1"}, ExpectedRowVersion: revision, Values: map[string]any{"status": "paid"}}},
		Inserts:          []RowMutation{{Values: map[string]any{"status": "new"}}},
	}
	if err := normalizeRowBatchMutationRequest(info, &request); err != nil {
		t.Fatal(err)
	}
	request.Inserts[0].Values["unknown"] = "value"
	if err := normalizeRowBatchMutationRequest(info, &request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
}

func TestRowMutationDigestBindsPayloadAndRenderedStatements(t *testing.T) {
	request := RowMutationRequest{
		Object: TableRef{Database: "orders", Table: "items"}, ExpectedRevision: "sha256:" + strings.Repeat("a", 64),
		Rows: []RowMutation{{Key: map[string]any{"id": "1"}, Values: map[string]any{"status": "paid"}}},
	}
	statements := []MutationSQLStatement{{Index: 0, SQL: "UPDATE items SET status='paid' WHERE id=1"}}
	digest := rowMutationDigest(mutationUpdate, request, statements)
	if digest != rowMutationDigest(mutationUpdate, request, statements) || !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("digest not deterministic: %q", digest)
	}
	request.MutationDigest = digest
	if err := verifyRowMutationDigest(mutationUpdate, request, statements); err != nil {
		t.Fatal(err)
	}
	request.Rows[0].Values["status"] = "refunded"
	if changed := rowMutationDigest(mutationUpdate, request, statements); changed == digest {
		t.Fatal("digest did not change with mutation payload")
	}
	if err := verifyRowMutationDigest(mutationUpdate, request, statements); !errors.Is(err, ErrMutationPreviewRequired) {
		t.Fatalf("expected preview required, got %v", err)
	}
}

func TestBatchMutationDigestBindsUpdatesAndInserts(t *testing.T) {
	request := RowBatchMutationRequest{
		Object: TableRef{Database: "orders", Table: "items"}, ExpectedRevision: "sha256:" + strings.Repeat("b", 64),
		Updates: []RowMutation{{Key: map[string]any{"id": "1"}, Values: map[string]any{"status": "paid"}}},
		Inserts: []RowMutation{{Values: map[string]any{"status": "new"}}},
	}
	statements := []MutationSQLStatement{{Index: 0, SQL: "UPDATE items SET status='paid' WHERE id=1"}, {Index: 1, SQL: "INSERT INTO items (status) VALUES ('new')"}}
	request.MutationDigest = batchMutationDigest(request, statements)
	if err := verifyBatchMutationDigest(request, statements); err != nil {
		t.Fatal(err)
	}
	request.Inserts[0].Values["status"] = "changed"
	if err := verifyBatchMutationDigest(request, statements); !errors.Is(err, ErrMutationPreviewRequired) {
		t.Fatalf("expected preview required, got %v", err)
	}
}
