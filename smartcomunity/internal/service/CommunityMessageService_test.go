package service

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"smartcommunity/internal/model"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type dryRunConnPool struct{}

func (dryRunConnPool) PrepareContext(context.Context, string) (*sql.Stmt, error) { return nil, nil }
func (dryRunConnPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, nil
}
func (dryRunConnPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, nil
}
func (dryRunConnPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row { return nil }

func TestPreloadCommunityUserIncludesRealNameWithoutSensitiveFields(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{
		SkipInitializeWithVersion: true,
		Conn:                      dryRunConnPool{},
	}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}

	var users []model.SysUser
	query := preloadCommunityUser(db).Find(&users).Statement.SQL.String()
	for _, want := range []string{"id", "real_name", "username", "avatar"} {
		if !strings.Contains(query, want) {
			t.Fatalf("expected %q in preload query: %s", want, query)
		}
	}
	for _, forbidden := range []string{"password", "mobile", "email", "account"} {
		if strings.Contains(query, forbidden) {
			t.Fatalf("unexpected sensitive column %q in preload query: %s", forbidden, query)
		}
	}
}
