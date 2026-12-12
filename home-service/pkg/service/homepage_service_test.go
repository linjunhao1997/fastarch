package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/linjunhao1997/contrib/pkg/authz"
	home_v1 "github.com/linjunhao1997/idl/pb/home"
	"gorm.io/gorm"

	"home-service/pkg/model"
)

const testApplicationId int64 = 4

func setupHomepageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := model.AutoMigrateModels(db); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func operatorCtx(accountId int64) context.Context {
	return authz.WithAccountId(context.Background(), accountId)
}

func TestGetHomepageFallsBackToDefault(t *testing.T) {
	svc := NewHomepageService(setupHomepageTestDB(t), testApplicationId)
	got, err := svc.GetHomepage(context.Background(), &home_v1.GetHomepageRequest{})
	if err != nil {
		t.Fatalf("get homepage: %v", err)
	}
	if got.DraftJson != DefaultHomepageJSON {
		t.Fatalf("default draft mismatch")
	}
	if got.Version != 0 || got.Id != "0" {
		t.Fatalf("default meta = (%s,%d)", got.Id, got.Version)
	}
}

func TestSaveDraftPublishAndPublishedRead(t *testing.T) {
	db := setupHomepageTestDB(t)
	svc := NewHomepageService(db, testApplicationId)
	content := `{"brandName":"测试企业","hero":{"title":"新标题"}}`

	saved, err := svc.SaveDraft(operatorCtx(7), &home_v1.SaveDraftRequest{ContentJson: content})
	if err != nil {
		t.Fatalf("save draft: %v", err)
	}
	if saved.Version != 1 || saved.DraftJson != content || saved.UpdatedBy != "7" {
		t.Fatalf("saved = %+v", saved)
	}

	published, err := svc.PublishHomepage(operatorCtx(8), &home_v1.PublishHomepageRequest{ExpectedVersion: 1})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.PublishedJson != content || published.PublishedAt == nil || published.Version != 2 {
		t.Fatalf("published = %+v", published)
	}

	got, err := svc.GetPublishedHomepage(context.Background(), &home_v1.GetPublishedHomepageRequest{})
	if err != nil {
		t.Fatalf("get published: %v", err)
	}
	if got.ContentJson != content || got.PublishedAt == nil {
		t.Fatalf("published read = %+v", got)
	}

	// 再写草稿不影响已发布
	next := `{"brandName":"草稿企业"}`
	if _, err := svc.SaveDraft(operatorCtx(9), &home_v1.SaveDraftRequest{ContentJson: next, ExpectedVersion: 2}); err != nil {
		t.Fatalf("second save: %v", err)
	}
	got, err = svc.GetPublishedHomepage(context.Background(), &home_v1.GetPublishedHomepageRequest{})
	if err != nil {
		t.Fatalf("get published after draft: %v", err)
	}
	if got.ContentJson != content {
		t.Fatalf("published changed by draft: %q", got.ContentJson)
	}
}

func TestSaveDraftVersionConflict(t *testing.T) {
	svc := NewHomepageService(setupHomepageTestDB(t), testApplicationId)
	content := `{"brandName":"A"}`
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: content}); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: content, ExpectedVersion: 1}); err != nil {
		t.Fatalf("second save: %v", err)
	}
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: content, ExpectedVersion: 1}); !errors.Is(err, ErrHomepageVersionConflict) {
		t.Fatalf("stale save err = %v, want conflict", err)
	}
}

func TestValidateHomepageJSON(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    error
	}{
		{"empty", "  ", ErrInvalidHomepageJson},
		{"array", `[1,2]`, ErrInvalidHomepageJson},
		{"bad", `{"a":`, ErrInvalidHomepageJson},
		{"ok", `{"brandName":"A"}`, nil},
	}
	for _, c := range cases {
		err := validateHomepageJSON(c.content)
		if !errors.Is(err, c.want) {
			t.Fatalf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}

	if err := validateHomepageJSON(strings.Repeat("x", maxHomepageContentBytes+1)); !errors.Is(err, ErrHomepageTooLarge) {
		t.Fatalf("too large err = %v", err)
	}
}

func TestPublishCreatesRelease(t *testing.T) {
	db := setupHomepageTestDB(t)
	svc := NewHomepageService(db, testApplicationId)
	content := `{"brandName":"快照企业","hero":{"title":"发布快照"}}`

	if _, err := svc.SaveDraft(operatorCtx(7), &home_v1.SaveDraftRequest{ContentJson: content}); err != nil {
		t.Fatalf("save draft: %v", err)
	}
	published, err := svc.PublishHomepage(operatorCtx(8), &home_v1.PublishHomepageRequest{ExpectedVersion: 1})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}

	var releases []model.HomepageRelease
	if err := db.Order("version DESC").Find(&releases).Error; err != nil {
		t.Fatalf("list releases: %v", err)
	}
	if len(releases) != 1 {
		t.Fatalf("releases = %d, want 1", len(releases))
	}
	if releases[0].Version != published.Version || releases[0].ContentJson != content {
		t.Fatalf("release = %+v, published version=%d", releases[0], published.Version)
	}
	if releases[0].Operator != "8" || releases[0].PublishedAt == nil {
		t.Fatalf("release audit = %+v", releases[0])
	}
}

func TestRollbackRestoresContentAndBumpsVersion(t *testing.T) {
	db := setupHomepageTestDB(t)
	svc := NewHomepageService(db, testApplicationId)
	first := `{"brandName":"第一版"}`
	second := `{"brandName":"第二版"}`

	if _, err := svc.SaveDraft(operatorCtx(7), &home_v1.SaveDraftRequest{ContentJson: first}); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := svc.PublishHomepage(operatorCtx(8), &home_v1.PublishHomepageRequest{ExpectedVersion: 1}); err != nil {
		t.Fatalf("publish first: %v", err)
	}
	if _, err := svc.SaveDraft(operatorCtx(7), &home_v1.SaveDraftRequest{ContentJson: second, ExpectedVersion: 2}); err != nil {
		t.Fatalf("save second: %v", err)
	}
	if _, err := svc.PublishHomepage(operatorCtx(8), &home_v1.PublishHomepageRequest{ExpectedVersion: 3}); err != nil {
		t.Fatalf("publish second: %v", err)
	}

	rolled, err := svc.RollbackHomepage(operatorCtx(9), &home_v1.RollbackHomepageRequest{Version: 2})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.PublishedJson != first || rolled.DraftJson != second || rolled.Version != 5 {
		t.Fatalf("rolled = %+v", rolled)
	}

	var snapshots []model.HomepageRelease
	if err := db.Order("version ASC").Find(&snapshots).Error; err != nil {
		t.Fatalf("snapshots: %v", err)
	}
	if len(snapshots) != 3 {
		t.Fatalf("snapshots = %d, want 3", len(snapshots))
	}
	last := snapshots[len(snapshots)-1]
	if last.Version != 5 || last.ContentJson != first || last.Note != "回滚自 v2" {
		t.Fatalf("rollback snapshot = %+v", last)
	}
}

func TestRollbackMissingRelease(t *testing.T) {
	svc := NewHomepageService(setupHomepageTestDB(t), testApplicationId)
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: `{"brandName":"A"}`}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := svc.PublishHomepage(operatorCtx(1), &home_v1.PublishHomepageRequest{}); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if _, err := svc.RollbackHomepage(operatorCtx(1), &home_v1.RollbackHomepageRequest{Version: 999}); !errors.Is(err, ErrHomepageReleaseNotFound) {
		t.Fatalf("rollback missing err = %v, want release not found", err)
	}
}

func TestReleaseRetention(t *testing.T) {
	db := setupHomepageTestDB(t)
	svc := NewHomepageService(db, testApplicationId)
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: `{"brandName":"保留测试"}`}); err != nil {
		t.Fatalf("save: %v", err)
	}
	for i := 0; i < maxHomepageReleases+1; i++ {
		if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: fmt.Sprintf(`{"brandName":"保留测试%d"}`, i)}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
		if _, err := svc.PublishHomepage(operatorCtx(1), &home_v1.PublishHomepageRequest{}); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
	}
	var count int64
	if err := db.Model(&model.HomepageRelease{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != maxHomepageReleases {
		t.Fatalf("releases = %d, want %d", count, maxHomepageReleases)
	}
}

// 幂等发布：草稿与线上一致时不再自增版本、不新增发布记录。
func TestPublishIdempotentWhenDraftEqualsPublished(t *testing.T) {
	db := setupHomepageTestDB(t)
	svc := NewHomepageService(db, testApplicationId)
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: `{"brandName":"幂等"}`}); err != nil {
		t.Fatalf("save: %v", err)
	}
	first, err := svc.PublishHomepage(operatorCtx(1), &home_v1.PublishHomepageRequest{})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	second, err := svc.PublishHomepage(operatorCtx(1), &home_v1.PublishHomepageRequest{})
	if err != nil {
		t.Fatalf("republish: %v", err)
	}
	if second.Version != first.Version {
		t.Fatalf("version bumped on no-op publish: %d -> %d", first.Version, second.Version)
	}
	var count int64
	if err := db.Model(&model.HomepageRelease{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("releases = %d, want 1", count)
	}
}

func TestListReleasesOrderAndCurrentVersion(t *testing.T) {
	svc := NewHomepageService(setupHomepageTestDB(t), testApplicationId)
	if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: `{"brandName":"列表"}`}); err != nil {
		t.Fatalf("save: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := svc.SaveDraft(operatorCtx(1), &home_v1.SaveDraftRequest{ContentJson: fmt.Sprintf(`{"brandName":"列表%d"}`, i)}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
		if _, err := svc.PublishHomepage(operatorCtx(1), &home_v1.PublishHomepageRequest{}); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
	}
	got, err := svc.ListHomepageReleases(context.Background(), &home_v1.ListHomepageReleasesRequest{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got.Releases) != 3 {
		t.Fatalf("releases = %d, want 3", len(got.Releases))
	}
	if got.Releases[0].Version <= got.Releases[2].Version {
		t.Fatalf("order wrong: first=%d last=%d", got.Releases[0].Version, got.Releases[2].Version)
	}
	// 初始版本 v4（fixture），每次改草稿再发布各加 1，共 3 次发布 → v7。
	if got.CurrentVersion != 7 {
		t.Fatalf("current version = %d, want 7", got.CurrentVersion)
	}
}
