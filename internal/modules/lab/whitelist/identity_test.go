package whitelist

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

const (
	uuidC = "33333333-3333-3333-3333-333333333333"
	uuidD = "44444444-4444-4444-4444-444444444444"
)

// withMojangURL 用测试服务器替换 Mojang 端点。
func withMojangURL(t *testing.T, target *string, serverURL string) {
	t.Helper()

	original := *target
	*target = serverURL
	t.Cleanup(func() { *target = original })
}

// 按名称解析，并使用 Mojang 返回的当前名称而不是请求里的名称。
func TestAddUsesMojangCanonicalName(t *testing.T) {
	resetTables(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := strings.TrimPrefix(r.URL.Path, "/"); got != "alice" {
			t.Errorf("请求路径 = %q，期望 alice", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"11111111111111111111111111111111","name":"AliceCanonical"}`))
	}))
	defer server.Close()

	withMojangURL(t, &mojangProfileURL, server.URL+"/")

	entry, err := Add(context.Background(), "alice")
	if err != nil {
		t.Fatalf("添加失败: %v", err)
	}
	if entry.UUID != uuidA {
		t.Fatalf("UUID = %q，期望 %q", entry.UUID, uuidA)
	}
	if entry.Name != "AliceCanonical" {
		t.Fatalf("名称 = %q，期望 Mojang 返回的 AliceCanonical", entry.Name)
	}
}

// 同一 UUID 再次添加时更新名称并保持单行，不重复插入。
func TestAddUpdatesExistingUUID(t *testing.T) {
	resetTables(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.TrimPrefix(r.URL.Path, "/") == "alice" {
			_, _ = w.Write([]byte(`{"id":"11111111111111111111111111111111","name":"Alice"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"11111111111111111111111111111111","name":"Alicia"}`))
	}))
	defer server.Close()

	withMojangURL(t, &mojangProfileURL, server.URL+"/")

	if _, err := Add(context.Background(), "alice"); err != nil {
		t.Fatalf("第一次添加失败: %v", err)
	}
	entry, err := Add(context.Background(), "alicia")
	if err != nil {
		t.Fatalf("第二次添加失败: %v", err)
	}
	if entry.UUID != uuidA || entry.Name != "Alicia" || !entry.Active {
		t.Fatalf("改名结果不符合预期: %+v", entry)
	}
	if got := countEntries(t); got != 1 {
		t.Fatalf("同 UUID 应更新而非插入，行数 = %d", got)
	}
}

func TestFindActiveByUUID(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)
	seedEntry(t, "Bob", uuidB)
	if err := Deactivate(uuidB); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	entry, err := FindActiveByUUID(uuidA)
	if err != nil {
		t.Fatalf("查找启用条目失败: %v", err)
	}
	if entry.UUID != uuidA {
		t.Fatalf("UUID = %q，期望 %q", entry.UUID, uuidA)
	}

	if _, err := FindActiveByUUID(uuidB); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("停用条目应返回 ErrRecordNotFound，实际 %v", err)
	}
	if _, err := FindActiveByUUID("not-a-uuid"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("非法 UUID 应返回 ErrRecordNotFound，实际 %v", err)
	}
}

func TestResolveName(t *testing.T) {
	var paths []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		paths = append(paths, path)

		switch path {
		case "11111111111111111111111111111111":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"11111111111111111111111111111111","name":"Notch"}`))
		case "22222222222222222222222222222222":
			w.WriteHeader(http.StatusNoContent)
		case "33333333333333333333333333333333":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	withMojangURL(t, &mojangSessionURL, server.URL+"/")

	name, err := ResolveName(context.Background(), uuidA)
	if err != nil {
		t.Fatalf("解析名称失败: %v", err)
	}
	if name != "Notch" {
		t.Fatalf("名称 = %q，期望 Notch", name)
	}
	if len(paths) != 1 || paths[0] != "11111111111111111111111111111111" {
		t.Fatalf("请求路径 = %v，期望不带连字符的 32 位 UUID", paths)
	}

	if _, err := ResolveName(context.Background(), uuidB); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("204 应返回 ErrPlayerNotFound，实际 %v", err)
	}
	if _, err := ResolveName(context.Background(), uuidC); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("404 应返回 ErrPlayerNotFound，实际 %v", err)
	}
	if _, err := ResolveName(context.Background(), uuidD); err == nil {
		t.Fatal("500 应返回错误")
	}
}

func TestRefreshNames(t *testing.T) {
	resetTables(t)

	seedEntry(t, "OldA", uuidA)
	seedEntry(t, "OldB", uuidB)
	seedEntry(t, "OldC", uuidC)
	seedEntry(t, "OldD", uuidD)

	resolved := map[string]string{
		uuidA: "NewA",       // 变化，应更新
		uuidB: "OldB",       // 未变化，不应写库
		uuidC: "",           // ErrPlayerNotFound，跳过
		uuidD: "invalid n!", // 名称非法，UpdateName 失败后继续
	}

	var reported []string
	updated, err := RefreshNames(
		context.Background(),
		func(_ context.Context, uuid string) (string, error) {
			name, ok := resolved[uuid]
			if !ok {
				t.Fatalf("未知 UUID: %s", uuid)
			}
			if name == "" {
				return "", ErrPlayerNotFound
			}
			return name, nil
		},
		func(uuid string, err error) {
			if uuid != uuidD || !errors.Is(err, ErrInvalidName) {
				t.Fatalf("onError 收到 uuid=%q err=%v", uuid, err)
			}
			reported = append(reported, uuid)
		},
	)
	if err != nil {
		t.Fatalf("RefreshNames 失败: %v", err)
	}
	if updated != 1 {
		t.Fatalf("更新行数 = %d，期望 1", updated)
	}
	if len(reported) != 1 {
		t.Fatalf("onError 调用次数 = %d，期望 1", len(reported))
	}

	names, err := NameMap()
	if err != nil {
		t.Fatalf("NameMap 失败: %v", err)
	}
	want := map[string]string{
		uuidA: "NewA",
		uuidB: "OldB",
		uuidC: "OldC",
		uuidD: "OldD",
	}
	for uuid, expected := range want {
		if names[uuid] != expected {
			t.Fatalf("%s 名称 = %q，期望 %q", uuid, names[uuid], expected)
		}
	}
}

// ResolveName 只接受与请求 UUID 一致的 Mojang 响应。
func TestResolveNameValidatesUUID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"44444444444444444444444444444444","name":"Alice"}`))
	}))
	defer server.Close()

	withMojangURL(t, &mojangSessionURL, server.URL+"/")

	if _, err := ResolveName(context.Background(), uuidA); err == nil {
		t.Fatal("UUID 不匹配时应返回错误")
	}

	uuidAware := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"11111111111111111111111111111111","name":"Alice"}`))
	}))
	defer uuidAware.Close()

	withMojangURL(t, &mojangSessionURL, uuidAware.URL+"/")

	name, err := ResolveName(context.Background(), uuidA)
	if err != nil {
		t.Fatalf("解析名称失败: %v", err)
	}
	if name != "Alice" {
		t.Fatalf("名称 = %q，期望 Alice", name)
	}
}
