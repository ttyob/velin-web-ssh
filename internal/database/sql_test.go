package database

import (
	"errors"
	"strings"
	"testing"
)

func TestSQLStatementCountHandlesQuotesCommentsAndDollarQuotes(t *testing.T) {
	for name, sql := range map[string]string{
		"single":        `SELECT 'semi;colon'`,
		"comment":       "SELECT 1 -- ; ignored\n;",
		"block comment": `SELECT '/* not comment */'; /* second ; */`,
		"dollar":        `SELECT $$a;b$$`,
	} {
		t.Run(name, func(t *testing.T) {
			count, err := sqlStatementCount(sql)
			if err != nil || count != 1 {
				t.Fatalf("count=%d err=%v", count, err)
			}
		})
	}
	if count, err := sqlStatementCount(`SELECT 1; SELECT 2`); err != nil || count != 2 {
		t.Fatalf("multiple count=%d err=%v", count, err)
	}
}

func TestNormalizeSQLRequestRequiresSingleStatementAndBoundedOptions(t *testing.T) {
	request := SQLRequest{Database: "orders", SQL: `SELECT 1; SELECT 2`, MaxRows: 500, TimeoutMS: 30000}
	if err := normalizeSQLRequest(&request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err=%v", err)
	}
	request.SQL = "SELECT 1;"
	request.MaxRows = 0
	request.TimeoutMS = 0
	if err := normalizeSQLRequest(&request); err != nil {
		t.Fatal(err)
	}
	if request.SQL != "SELECT 1" || request.MaxRows != 500 || request.TimeoutMS != 30000 {
		t.Fatalf("normalized=%+v", request)
	}
}

func TestFirstSQLKeywordSkipsComments(t *testing.T) {
	if command := firstSQLKeyword("/* lead */ -- line\n SELECT 1"); command != "SELECT" {
		t.Fatalf("command=%q", command)
	}
	if !strings.EqualFold(firstSQLKeyword("WITH x AS (SELECT 1) SELECT * FROM x"), "WITH") {
		t.Fatal("WITH not recognized")
	}
}
