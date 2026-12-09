package survey_routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/session_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/perms"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/session"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	ipOne = "1.2.3.4:1111"
	ipTwo = "1.2.3.5:2222"
)

func TestMain(m *testing.M) {
	config.Set(&config.Config{})
	perms.MustInitialize()

	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		panic(err)
	}

	code := m.Run()

	cleanup()
	os.Exit(code)
}

// newRouter 建立测试路由。user 为 nil 时以游客身份访问。
func newRouter(t *testing.T, user *models.User) http.Handler {
	t.Helper()

	gin.SetMode(gin.TestMode)

	engine := gin.New()
	if err := engine.SetTrustedProxies(nil); err != nil {
		t.Fatalf("设置可信代理失败: %v", err)
	}
	if user != nil {
		engine.Use(func(c *gin.Context) {
			session.Manager.Set(c, session_util.KeyUserId, user.ID)
			c.Next()
		})
	}
	Bind(engine.Group("/lab-v1"))

	return session.Manager.LoadAndSave(engine)
}

// newUser 创建指定角色的用户。
func newUser(t *testing.T, role perm_util.Role) *models.User {
	t.Helper()

	user := models.User{
		Username:     fmt.Sprintf("user_%d", time.Now().UnixNano()),
		PasswordHash: "x",
		Role:         role,
	}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	return &user
}

// resetTables 清空问卷相关表，包括软删除行。
func resetTables(t *testing.T) {
	t.Helper()

	for _, table := range []string{"survey_submissions", "survey_versions", "surveys"} {
		if err := store.DB.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatalf("清理 %s 失败: %v", table, err)
		}
	}
}

func do(t *testing.T, handler http.Handler, method, path string, body any, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequest(method, path, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func decodeData(t *testing.T, w *httptest.ResponseRecorder, dest any) {
	t.Helper()

	var resp struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body.String())
	}
	if err := json.Unmarshal(resp.Data, dest); err != nil {
		t.Fatalf("解析 data 失败: %v, body=%s", err, w.Body.String())
	}
}

type optionJSON struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Other     bool   `json:"other"`
	Exclusive bool   `json:"exclusive"`
}

type questionJSON struct {
	ID        string       `json:"id"`
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Required  bool         `json:"required"`
	Regex     string       `json:"regex"`
	MinLength int          `json:"min_length"`
	MaxLength int          `json:"max_length"`
	Multiline bool         `json:"multiline"`
	Options   []optionJSON `json:"options"`
}

type detailJSON struct {
	ID             uint           `json:"id"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	CurrentVersion int64          `json:"current_version"`
	Version        int64          `json:"version"`
	Versions       []int64        `json:"versions"`
	Visibility     string         `json:"visibility"`
	MaxSubmissions int            `json:"max_submissions"`
	Enabled        bool           `json:"enabled"`
	Skin           string         `json:"skin"`
	PublicToken    string         `json:"public_token"`
	Slug           *string        `json:"slug"`
	Questions      []questionJSON `json:"questions"`
}

type fillJSON struct {
	ID             uint           `json:"id"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	Version        int64          `json:"version"`
	Visibility     string         `json:"visibility"`
	Skin           string         `json:"skin"`
	Questions      []questionJSON `json:"questions"`
	MaxSubmissions int            `json:"max_submissions"`
	Used           int            `json:"submissions_used"`
	Remaining      int            `json:"remaining_submissions"`
	CanSubmit      bool           `json:"can_submit"`
}

type submissionsJSON struct {
	Items []struct {
		ID       uint   `json:"id"`
		Version  int64  `json:"version"`
		UserID   *uint  `json:"user_id"`
		Username string `json:"username"`
		IP       string `json:"ip"`
		Answers  []struct {
			QuestionID string   `json:"question_id"`
			OptionIDs  []string `json:"option_ids"`
			Text       string   `json:"text"`
		} `json:"answers"`
	} `json:"items"`
	Total int64 `json:"total"`
}

// multipleChoiceQuestions 返回一道单选题与一道含“其它”“以上都不是”的多选题。
func multipleChoiceQuestions() []map[string]any {
	return []map[string]any{
		{
			"type": "single", "title": "是否已满 18 岁", "required": true,
			"options": []map[string]any{{"label": "是"}, {"label": "否"}},
		},
		{
			"type": "multiple", "title": "感兴趣的内容", "required": true,
			"options": []map[string]any{
				{"label": "建筑"},
				{"label": "红石"},
				{"label": "其它", "other": true},
				{"label": "以上都不是", "exclusive": true},
			},
		},
	}
}

// createSurvey 创建问卷并返回详情。
func createSurvey(t *testing.T, handler http.Handler, body map[string]any) detailJSON {
	t.Helper()

	w := do(t, handler, "POST", "/lab-v1/survey", body, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("创建问卷返回 %d，body=%s", w.Code, w.Body.String())
	}
	var detail detailJSON
	decodeData(t, w, &detail)
	return detail
}

func TestSurveyCRUDAndVersioning(t *testing.T) {
	resetTables(t)
	creator := newUser(t, perm_util.RoleOperator)
	handler := newRouter(t, creator)

	questions := []map[string]any{
		{"type": "text", "title": "邮箱", "required": true},
		{
			"type": "single", "title": "是否已满 18 岁", "required": true,
			"options": []map[string]any{{"label": "是"}, {"label": "否"}},
		},
		{
			"type": "multiple", "title": "感兴趣的内容", "required": false,
			"options": []map[string]any{
				{"label": "建筑"},
				{"label": "其它", "other": true},
				{"label": "以上都不是", "exclusive": true},
			},
		},
	}

	created := createSurvey(t, handler, map[string]any{
		"title":           "Seatide 白名单问卷",
		"description":     "请如实填写",
		"visibility":      "public",
		"max_submissions": 1,
		"skin":            "glass",
		"questions":       questions,
	})

	if created.Visibility != "public" || created.MaxSubmissions != 1 || !created.Enabled {
		t.Fatalf("创建默认值不符合预期: %+v", created)
	}
	if created.Skin != "glass" {
		t.Fatalf("创建皮肤 = %q，期望 glass", created.Skin)
	}
	if len(created.PublicToken) != 32 {
		t.Fatalf("public_token 长度 = %d，期望 32", len(created.PublicToken))
	}
	if created.Version <= 0 || created.CurrentVersion != created.Version {
		t.Fatalf("创建版本应为发布时间戳: %+v", created)
	}
	if len(created.Versions) != 1 || created.Versions[0] != created.Version {
		t.Fatalf("创建响应版本列表不符合预期: %+v", created.Versions)
	}
	if len(created.Questions) != 3 {
		t.Fatalf("题目数 = %d，期望 3", len(created.Questions))
	}
	for i, question := range created.Questions {
		if question.ID != fmt.Sprintf("q%d", i+1) {
			t.Fatalf("第 %d 题 ID = %q，期望 q%d", i+1, question.ID, i+1)
		}
		if len(question.Options) > 0 {
			for j, option := range question.Options {
				if option.ID != fmt.Sprintf("o%d", j+1) {
					t.Fatalf("第 %d 题第 %d 个选项 ID = %q，期望 o%d", i+1, j+1, option.ID, j+1)
				}
			}
		}
	}

	id := fmt.Sprint(created.ID)
	newTitle := "Seatide 白名单问卷（第二版）"
	w := do(t, handler, "PATCH", "/lab-v1/survey/"+id, map[string]any{
		"title":     newTitle,
		"questions": []map[string]any{{"type": "text", "title": "联系方式", "required": true}},
	}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("更新返回 %d，body=%s", w.Code, w.Body.String())
	}
	var updated detailJSON
	decodeData(t, w, &updated)
	if updated.Version <= created.Version || updated.CurrentVersion != updated.Version || updated.Title != newTitle {
		t.Fatalf("更新后版本/标题不符合预期: %+v", updated)
	}
	if len(updated.Versions) != 2 || updated.Versions[0] != updated.Version || updated.Versions[1] != created.Version {
		t.Fatalf("更新响应版本列表不符合预期: %+v", updated.Versions)
	}
	if len(updated.Questions) != 1 || updated.Questions[0].Title != "联系方式" {
		t.Fatalf("更新后题目不符合预期: %+v", updated.Questions)
	}
	var version2 labmodels.SurveyVersion
	if err := store.DB.Where("survey_id = ? AND version = ?", created.ID, updated.Version).First(&version2).Error; err != nil {
		t.Fatalf("读取最新版本失败: %v", err)
	}
	if version2.CreatedBy != creator.ID {
		t.Fatalf("新版本 created_by = %d，期望保持为问卷创建者 %d", version2.CreatedBy, creator.ID)
	}

	// 旧版本仍按快照读取
	w = do(t, handler, "GET", "/lab-v1/survey/"+id+"?version="+fmt.Sprint(created.Version), nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("读取旧版本返回 %d，body=%s", w.Code, w.Body.String())
	}
	var old detailJSON
	decodeData(t, w, &old)
	if old.Version != created.Version || old.CurrentVersion != updated.Version || old.Title != "Seatide 白名单问卷" || len(old.Questions) != 3 {
		t.Fatalf("旧版本快照不符合预期: %+v", old)
	}

	// 只改设置不产生新版本
	w = do(t, handler, "PATCH", "/lab-v1/survey/"+id, map[string]any{"enabled": false}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("停用返回 %d，body=%s", w.Code, w.Body.String())
	}
	var disabled detailJSON
	decodeData(t, w, &disabled)
	if disabled.Version != updated.Version || disabled.Enabled {
		t.Fatalf("停用后版本/状态不符合预期: %+v", disabled)
	}

	// 只改皮肤同样不产生新版本
	w = do(t, handler, "PATCH", "/lab-v1/survey/"+id, map[string]any{"skin": "heroui"}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("切换皮肤返回 %d，body=%s", w.Code, w.Body.String())
	}
	var reskinned detailJSON
	decodeData(t, w, &reskinned)
	if reskinned.Version != updated.Version || reskinned.Skin != "heroui" {
		t.Fatalf("切换皮肤后版本/皮肤不符合预期: %+v", reskinned)
	}

	// 内容未变化时不产生新版本
	w = do(t, handler, "PATCH", "/lab-v1/survey/"+id, map[string]any{
		"title":     disabled.Title,
		"questions": []map[string]any{{"type": "text", "title": "联系方式", "required": true}},
	}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("无变化更新返回 %d，body=%s", w.Code, w.Body.String())
	}
	var unchanged detailJSON
	decodeData(t, w, &unchanged)
	if unchanged.Version != updated.Version || unchanged.Title != disabled.Title {
		t.Fatalf("无变化更新后版本/标题不符合预期: %+v", unchanged)
	}

	// token 各不相同
	second := createSurvey(t, handler, map[string]any{
		"title":     "第二份问卷",
		"questions": []map[string]any{{"type": "text", "title": "备注", "required": false}},
	})
	if second.PublicToken == created.PublicToken {
		t.Fatal("两份问卷的 public_token 相同")
	}

	// 软删除：详情 404，行仍在
	if w = do(t, handler, "DELETE", "/lab-v1/survey/"+id, nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("删除返回 %d，body=%s", w.Code, w.Body.String())
	}
	if w = do(t, handler, "GET", "/lab-v1/survey/"+id, nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("删除后详情返回 %d，期望 404", w.Code)
	}
	var unscoped int64
	if err := store.DB.Unscoped().Model(&labmodels.Survey{}).Where("id = ?", created.ID).Count(&unscoped).Error; err != nil {
		t.Fatalf("查询已删除问卷失败: %v", err)
	}
	if unscoped != 1 {
		t.Fatalf("软删除行数 = %d，期望 1", unscoped)
	}
	var versionCount int64
	if err := store.DB.Model(&labmodels.SurveyVersion{}).
		Where("survey_id = ?", created.ID).
		Count(&versionCount).Error; err != nil {
		t.Fatalf("查询历史版本失败: %v", err)
	}
	if versionCount != 2 {
		t.Fatalf("软删除后历史版本数 = %d，期望 2", versionCount)
	}

	// 空列表序列化为 []，不是 null
	w = do(t, handler, "GET", "/lab-v1/survey?keyword=不存在的问卷", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("空列表应序列化为 []，body=%s", w.Body.String())
	}
}

func TestSurveyDetailUsesConsistentSnapshot(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	created := createSurvey(t, admin, map[string]any{
		"title":     "并发读取测试",
		"questions": []map[string]any{{"type": "text", "title": "备注"}},
	})

	var blockSurveyQuery atomic.Bool
	blockSurveyQuery.Store(true)
	queryReached := make(chan struct{})
	releaseQuery := make(chan struct{})
	callbackName := "test:block_survey_detail_query"
	if err := store.DB.Callback().Query().After("gorm:query").Register(callbackName, func(db *gorm.DB) {
		if db.Statement.Schema != nil && db.Statement.Schema.Table == "surveys" && blockSurveyQuery.CompareAndSwap(true, false) {
			close(queryReached)
			<-releaseQuery
		}
	}); err != nil {
		t.Fatalf("注册查询回调失败: %v", err)
	}
	t.Cleanup(func() { _ = store.DB.Callback().Query().Remove(callbackName) })

	released := false
	defer func() {
		if !released {
			close(releaseQuery)
		}
	}()

	detailPath := "/lab-v1/survey/" + fmt.Sprint(created.ID)
	req, err := http.NewRequest(http.MethodGet, detailPath, nil)
	if err != nil {
		t.Fatalf("构造详情请求失败: %v", err)
	}
	req.RemoteAddr = ipOne
	detailResp := httptest.NewRecorder()
	detailDone := make(chan struct{})
	go func() {
		admin.ServeHTTP(detailResp, req)
		close(detailDone)
	}()

	select {
	case <-queryReached:
	case <-time.After(5 * time.Second):
		t.Fatal("详情查询未进入测试回调")
	}

	updateResp := do(t, admin, http.MethodPatch, detailPath, map[string]any{"title": "并发读取测试 v2"}, ipOne)
	if updateResp.Code != http.StatusOK {
		close(releaseQuery)
		released = true
		t.Fatalf("更新返回 %d，body=%s", updateResp.Code, updateResp.Body.String())
	}
	close(releaseQuery)
	released = true

	select {
	case <-detailDone:
	case <-time.After(5 * time.Second):
		t.Fatal("详情请求未结束")
	}

	var snapshot detailJSON
	decodeData(t, detailResp, &snapshot)
	if snapshot.CurrentVersion != created.Version || snapshot.Version != created.Version || len(snapshot.Versions) != 1 {
		t.Fatalf("详情应来自更新前的同一快照，实际 current=%d version=%d versions=%v",
			snapshot.CurrentVersion, snapshot.Version, snapshot.Versions)
	}

	var updateDetail detailJSON
	decodeData(t, updateResp, &updateDetail)
	latestResp := do(t, admin, http.MethodGet, detailPath, nil, ipOne)
	if latestResp.Code != http.StatusOK {
		t.Fatalf("读取最新详情返回 %d，body=%s", latestResp.Code, latestResp.Body.String())
	}
	var latest detailJSON
	decodeData(t, latestResp, &latest)
	if latest.CurrentVersion != updateDetail.Version || latest.Version != updateDetail.Version || len(latest.Versions) != 2 {
		t.Fatalf("后续详情未返回新版本，实际 current=%d version=%d versions=%v",
			latest.CurrentVersion, latest.Version, latest.Versions)
	}
}

func TestSurveyValidation(t *testing.T) {
	resetTables(t)
	handler := newRouter(t, newUser(t, perm_util.RoleOperator))

	textQuestion := []map[string]any{{"type": "text", "title": "邮箱", "required": true}}
	base := func() map[string]any {
		return map[string]any{"title": "有效标题", "questions": textQuestion}
	}

	cases := map[string]map[string]any{
		"空标题": {},
		"最大提交次数为 0": func() map[string]any {
			body := base()
			body["max_submissions"] = 0
			return body
		}(),
		"非法可见性": func() map[string]any {
			body := base()
			body["visibility"] = "secret"
			return body
		}(),
		"非法皮肤": func() map[string]any {
			body := base()
			body["skin"] = "neon"
			return body
		}(),
		"单选题少于两个选项": {
			"title": "题目过少",
			"questions": []map[string]any{{
				"type": "single", "title": "单选",
				"options": []map[string]any{{"label": "唯一"}},
			}},
		},
		"同一题两个其它选项": {
			"title": "其它选项冲突",
			"questions": []map[string]any{{
				"type": "multiple", "title": "多选",
				"options": []map[string]any{
					{"label": "其它一", "other": true},
					{"label": "其它二", "other": true},
				},
			}},
		},
		"文本题带选项": {
			"title": "文本题冲突",
			"questions": []map[string]any{{
				"type": "text", "title": "文本",
				"options": []map[string]any{{"label": "不该有"}},
			}},
		},
		"非法正则": {
			"title": "正则无效",
			"questions": []map[string]any{{
				"type": "text", "title": "文本", "regex": "[",
			}},
		},
		"长度范围非法": {
			"title": "长度无效",
			"questions": []map[string]any{{
				"type": "text", "title": "文本", "min_length": 10, "max_length": 5,
			}},
		},
		"长度区间不是严格递增": {
			"title": "长度区间无效",
			"questions": []map[string]any{{
				"type": "text", "title": "文本", "min_length": 5, "max_length": 5,
			}},
		},
		"非文本题带文本约束": {
			"title": "约束冲突",
			"questions": []map[string]any{{
				"type": "single", "title": "单选", "multiline": false,
				"options": []map[string]any{{"label": "是"}, {"label": "否"}},
			}},
		},
		"超长标题": func() map[string]any {
			body := base()
			body["title"] = strings.Repeat("长", 201)
			return body
		}(),
	}

	for name, body := range cases {
		if w := do(t, handler, "POST", "/lab-v1/survey", body, ipOne); w.Code != http.StatusBadRequest {
			t.Fatalf("%s 返回 %d，期望 400，body=%s", name, w.Code, w.Body.String())
		}
	}

	created := createSurvey(t, handler, base())
	if created.Skin != "heroui" {
		t.Fatalf("默认皮肤 = %q，期望 heroui", created.Skin)
	}
	if w := do(t, handler, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{}, ipOne); w.Code != http.StatusBadRequest {
		t.Fatalf("空更新返回 %d，期望 400，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, handler, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{"skin": "neon"}, ipOne); w.Code != http.StatusBadRequest {
		t.Fatalf("非法皮肤更新返回 %d，期望 400，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyTextQuestionConstraints(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "文本约束问卷",
		"visibility":      "public",
		"max_submissions": 100,
		"questions": []map[string]any{
			{
				"type": "text", "title": "邮箱", "required": true,
				"regex": `^[^@\s]+@[^@\s]+\.[^@\s]+$`, "min_length": 1, "max_length": 5, "multiline": false,
			},
			{
				"type": "text", "title": "昵称", "required": true,
				"min_length": 2, "max_length": 4,
			},
			{"type": "text", "title": "备注", "required": false},
		},
	})

	if len(created.Questions) != 3 {
		t.Fatalf("题目数量 = %d，期望 3", len(created.Questions))
	}
	email := created.Questions[0]
	if email.Regex == "" || email.MinLength != 1 || email.MaxLength != 5 || email.Multiline {
		t.Fatalf("邮箱题约束未按请求保存: %+v", email)
	}
	nickname := created.Questions[1]
	if nickname.MinLength != 2 || nickname.MaxLength != 4 || !nickname.Multiline {
		t.Fatalf("昵称题约束不符合预期: %+v", nickname)
	}
	defaults := created.Questions[2]
	if defaults.Regex != "" || defaults.MinLength != 0 || defaults.MaxLength != 999 || !defaults.Multiline {
		t.Fatalf("文本题默认约束不符合预期: %+v", defaults)
	}

	path := "/lab-v1/survey/fill/" + created.PublicToken
	invalidCases := map[string][]map[string]any{
		"正则不匹配": {
			{"question_id": "q1", "text": "not-an-email"},
			{"question_id": "q2", "text": "ok"},
		},
		"短于最小长度": {
			{"question_id": "q1", "text": "a@b.c"},
			{"question_id": "q2", "text": "a"},
		},
		"长于最大长度": {
			{"question_id": "q1", "text": "a@b.c"},
			{"question_id": "q2", "text": "abcde"},
		},
	}
	for name, answers := range invalidCases {
		w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 返回 %d，期望 400，body=%s", name, w.Code, w.Body.String())
		}
	}

	// 邮箱题的正则优先于 5 字符长度上限：只要正则匹配，长度不参与校验。
	valid := []map[string]any{
		{"question_id": "q1", "text": "user@example.com"},
		{"question_id": "q2", "text": "abcd"},
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": valid}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("正则优先的合法答案返回 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveySubmitRequiresTurnstileWhenEnabled(t *testing.T) {
	resetTables(t)
	previous := config.Get()
	config.Set(&config.Config{Turnstile: config.Turnstile{
		Enabled:          true,
		Secret:           "test-secret",
		AllowedHostnames: []string{"seatide.net"},
	}})
	t.Cleanup(func() { config.Set(previous) })

	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)
	created := createSurvey(t, admin, map[string]any{
		"title":      "需要人机验证的问卷",
		"visibility": "public",
		"questions":  []map[string]any{{"type": "text", "title": "备注"}},
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken + "/submissions"

	w := do(t, guest, http.MethodPost, path, map[string]any{
		"version": created.Version,
		"answers": []map[string]any{{"question_id": "q1", "text": "测试回答"}},
	}, ipOne)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "请完成人机验证") {
		t.Fatalf("缺少 Turnstile Token 应返回 400，得到 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyPublicFillAndIPIdentity(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "公开问卷",
		"visibility":      "public",
		"max_submissions": 1,
		"skin":            "glass",
		"questions":       multipleChoiceQuestions(),
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken

	w := do(t, guest, "GET", path, nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("游客获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	var fill fillJSON
	decodeData(t, w, &fill)
	if !fill.CanSubmit || fill.Remaining != 1 || fill.Used != 0 || fill.Version != created.Version {
		t.Fatalf("填写视图不符合预期: %+v", fill)
	}
	if fill.Skin != "glass" {
		t.Fatalf("填写视图皮肤 = %q，期望 glass", fill.Skin)
	}
	if fill.Visibility != "public" {
		t.Fatalf("填写视图可见性 = %q，期望 public", fill.Visibility)
	}

	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o1", "o3"}, "text": "红石电路"},
	}

	w = do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("游客提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	var submission labmodels.SurveySubmission
	if err := store.DB.Order("id").First(&submission).Error; err != nil {
		t.Fatalf("读取提交失败: %v", err)
	}
	if submission.UserID != nil || submission.IP != "1.2.3.4" {
		t.Fatalf("游客提交身份不符合预期: user_id=%v ip=%q", submission.UserID, submission.IP)
	}

	// 同 IP 第二次提交被拒
	if w = do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne); w.Code != http.StatusConflict {
		t.Fatalf("同 IP 第二次提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
	// 换 IP 可以提交
	if w = do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("换 IP 提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	w = do(t, admin, "GET", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/submissions", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("提交列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	var listed submissionsJSON
	decodeData(t, w, &listed)
	if listed.Total != 2 || len(listed.Items) != 2 {
		t.Fatalf("提交列表条数不符合预期: %+v", listed)
	}
	if listed.Items[0].IP != "1.2.3.5" || listed.Items[1].IP != "1.2.3.4" {
		t.Fatalf("提交列表按 id 倒序，实际 %q/%q", listed.Items[0].IP, listed.Items[1].IP)
	}
	if listed.Items[1].Version != created.Version || listed.Items[1].UserID != nil || listed.Items[1].Answers[1].Text != "红石电路" {
		t.Fatalf("提交详情不符合预期: %+v", listed.Items[1])
	}

	// 列表统计提交数，不按版本过滤
	w = do(t, admin, "GET", "/lab-v1/survey?keyword=公开问卷", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("问卷列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	var surveys struct {
		Items []struct {
			ID              uint  `json:"id"`
			SubmissionCount int64 `json:"submission_count"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	decodeData(t, w, &surveys)
	if surveys.Total != 1 || len(surveys.Items) != 1 || surveys.Items[0].SubmissionCount != 2 {
		t.Fatalf("列表提交数不符合预期: %+v", surveys)
	}
}

func TestDeleteSurveySubmissionReleasesQuota(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	member := newRouter(t, newUser(t, perm_util.RoleBasic))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "可删除提交的问卷",
		"visibility":      "public",
		"max_submissions": 1,
		"questions":       multipleChoiceQuestions(),
	})
	other := createSurvey(t, admin, map[string]any{
		"title":           "另一份问卷",
		"visibility":      "public",
		"max_submissions": 1,
		"questions":       multipleChoiceQuestions(),
	})
	fillPath := "/lab-v1/survey/fill/" + created.PublicToken
	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o2"}},
	}

	if w := do(t, member, "POST", fillPath+"/submissions", map[string]any{
		"version": created.Version,
		"answers": answers,
	}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("登录用户提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	w := do(t, admin, "GET", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/submissions", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("提交列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	var listed submissionsJSON
	decodeData(t, w, &listed)
	if listed.Total != 1 || len(listed.Items) != 1 {
		t.Fatalf("删除前提交列表不符合预期: %+v", listed)
	}
	submissionID := listed.Items[0].ID
	deletePath := "/lab-v1/survey/" + fmt.Sprint(created.ID) + "/submissions/" + fmt.Sprint(submissionID)

	// 普通用户不能删除提交，填写者也不能通过问卷 ID 越权删除其他问卷的数据。
	if w := do(t, member, "DELETE", deletePath, nil, ipOne); w.Code != http.StatusForbidden {
		t.Fatalf("普通用户删除提交返回 %d，期望 403，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, admin, "DELETE", "/lab-v1/survey/"+fmt.Sprint(other.ID)+"/submissions/"+fmt.Sprint(submissionID), nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("跨问卷删除提交返回 %d，期望 404，body=%s", w.Code, w.Body.String())
	}

	if w := do(t, admin, "DELETE", deletePath, nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("管理员删除提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	var deleted labmodels.SurveySubmission
	if err := store.DB.Unscoped().First(&deleted, submissionID).Error; err != nil {
		t.Fatalf("读取软删除提交失败: %v", err)
	}
	if !deleted.DeletedAt.Valid {
		t.Fatal("提交应保留记录并标记 deleted_at")
	}

	w = do(t, admin, "GET", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/submissions", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("删除后提交列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	listed = submissionsJSON{}
	decodeData(t, w, &listed)
	if listed.Total != 0 || len(listed.Items) != 0 {
		t.Fatalf("软删除提交不应出现在列表: %+v", listed)
	}

	// 账号换 IP 后也立即恢复额度，证明 deleted_at 从账号 quota 中排除了这次提交。
	w = do(t, member, "GET", fillPath, nil, ipTwo)
	if w.Code != http.StatusOK {
		t.Fatalf("删除后读取登录用户填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	var fill fillJSON
	decodeData(t, w, &fill)
	if fill.Used != 0 || fill.Remaining != 1 || !fill.CanSubmit {
		t.Fatalf("删除后账号 quota 未释放: %+v", fill)
	}

	// 原 IP 的匿名 quota 也已释放，可以再次提交。
	w = do(t, guest, "GET", fillPath, nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("删除后读取游客填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	fill = fillJSON{}
	decodeData(t, w, &fill)
	if fill.Used != 0 || fill.Remaining != 1 || !fill.CanSubmit {
		t.Fatalf("删除后 IP quota 未释放: %+v", fill)
	}
	if w := do(t, guest, "POST", fillPath+"/submissions", map[string]any{
		"version": created.Version,
		"answers": answers,
	}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("删除后原 IP 重新提交返回 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyQuotaIdentity(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	user := newUser(t, perm_util.RoleBasic)
	member := newRouter(t, user)
	user2 := newUser(t, perm_util.RoleBasic)
	member2 := newRouter(t, user2)
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "站内公开问卷",
		"visibility":      "public",
		"max_submissions": 1,
		"questions":       multipleChoiceQuestions(),
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken
	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o2"}},
		{"question_id": "q2", "option_ids": []string{"o4"}},
	}

	if w := do(t, member, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("登录用户提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	var submission labmodels.SurveySubmission
	if err := store.DB.Order("id").First(&submission).Error; err != nil {
		t.Fatalf("读取提交失败: %v", err)
	}
	if submission.UserID == nil || *submission.UserID != user.ID || submission.IP != "1.2.3.4" {
		t.Fatalf("登录用户提交身份不符合预期: user_id=%v ip=%q", submission.UserID, submission.IP)
	}

	// 同一 IP 下的匿名提交与登录提交共享配额，直接被拒。
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne); w.Code != http.StatusConflict {
		t.Fatalf("同 IP 游客提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}

	// 填写视图同样按 IP 统计，游客看到次数已用完。
	w := do(t, guest, "GET", path, nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("游客获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	var fill fillJSON
	decodeData(t, w, &fill)
	if fill.Used != 1 || fill.Remaining != 0 || fill.CanSubmit {
		t.Fatalf("填写视图应按 IP 显示配额耗尽: %+v", fill)
	}

	// 同一账号换 IP 也共享配额：登录用户的账号次数已用完。
	if w := do(t, member, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipTwo); w.Code != http.StatusConflict {
		t.Fatalf("同一账号换 IP 提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
	w = do(t, member, "GET", path, nil, ipTwo)
	if w.Code != http.StatusOK {
		t.Fatalf("登录用户获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	decodeData(t, w, &fill)
	if fill.Used != 1 || fill.Remaining != 0 || fill.CanSubmit {
		t.Fatalf("填写视图应按账号显示配额耗尽: %+v", fill)
	}

	// 另一个账号在全新 IP 下不受影响，可以提交；该 IP 的游客随即被拒。
	if w := do(t, member2, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("另一账号提交返回 %d，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipTwo); w.Code != http.StatusConflict {
		t.Fatalf("换 IP 后游客提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}

	w = do(t, admin, "GET", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/submissions", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("提交列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	var listed submissionsJSON
	decodeData(t, w, &listed)
	if listed.Total != 2 {
		t.Fatalf("提交列表条数不符合预期: %+v", listed)
	}
	if listed.Items[0].Username != user2.Username || listed.Items[1].Username != user.Username {
		t.Fatalf("提交列表用户信息不符合预期: %+v", listed)
	}

	// IP 与账号是两个独立配额：各自只消耗一次时，换到对方维度仍保有余额。
	pool := createSurvey(t, admin, map[string]any{
		"title":           "双维度配额",
		"visibility":      "public",
		"max_submissions": 2,
		"questions":       multipleChoiceQuestions(),
	})
	poolPath := "/lab-v1/survey/fill/" + pool.PublicToken
	user3 := newUser(t, perm_util.RoleBasic)
	member3 := newRouter(t, user3)

	if w := do(t, member3, "POST", poolPath+"/submissions", map[string]any{"version": pool.Version, "answers": answers}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("双维度首次提交返回 %d，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "POST", poolPath+"/submissions", map[string]any{"version": pool.Version, "answers": answers}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("双维度游客提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 账号 1 次、IP 1 次，互不重叠；两者都未到上限 2，仍可提交。
	if w := do(t, member3, "POST", poolPath+"/submissions", map[string]any{"version": pool.Version, "answers": answers}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("双维度交叉提交返回 %d，body=%s", w.Code, w.Body.String())
	}
	// 此时账号与 IP 都已用满 2 次。
	if w := do(t, member3, "POST", poolPath+"/submissions", map[string]any{"version": pool.Version, "answers": answers}, ipTwo); w.Code != http.StatusConflict {
		t.Fatalf("双维度账号用满后提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "POST", poolPath+"/submissions", map[string]any{"version": pool.Version, "answers": answers}, ipTwo); w.Code != http.StatusConflict {
		t.Fatalf("双维度 IP 用满后提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyNormalizesClientIP(t *testing.T) {
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)
	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o2"}},
	}

	create := func(t *testing.T, title string) (string, int64) {
		t.Helper()
		resetTables(t)
		created := createSurvey(t, admin, map[string]any{
			"title":           title,
			"visibility":      "public",
			"max_submissions": 1,
			"questions":       multipleChoiceQuestions(),
		})
		return "/lab-v1/survey/fill/" + created.PublicToken, created.Version
	}

	t.Run("IPv4-mapped IPv6 与 IPv4 共享配额", func(t *testing.T) {
		path, version := create(t, "IPv4 规范化问卷")

		if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": version, "answers": answers}, "[::ffff:1.2.3.4]:1111"); w.Code != http.StatusOK {
			t.Fatalf("IPv4-mapped 提交返回 %d，body=%s", w.Code, w.Body.String())
		}

		var submission labmodels.SurveySubmission
		if err := store.DB.Order("id").First(&submission).Error; err != nil {
			t.Fatalf("读取提交失败: %v", err)
		}
		if submission.IP != "1.2.3.4" {
			t.Fatalf("提交 IP = %q，期望规范化后的 1.2.3.4", submission.IP)
		}

		if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": version, "answers": answers}, "1.2.3.4:2222"); w.Code != http.StatusConflict {
			t.Fatalf("同 IP 的 IPv4 提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
		}

		w := do(t, guest, "GET", path, nil, "1.2.3.4:3333")
		if w.Code != http.StatusOK {
			t.Fatalf("获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
		}
		var fill fillJSON
		decodeData(t, w, &fill)
		if fill.Used != 1 || fill.CanSubmit {
			t.Fatalf("规范化后应按同一 IP 显示配额耗尽: %+v", fill)
		}
	})

	t.Run("IPv6 不同写法共享配额", func(t *testing.T) {
		path, version := create(t, "IPv6 规范化问卷")

		if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": version, "answers": answers}, "[2001:0db8:0000:0000:0000:0000:0000:0001]:1111"); w.Code != http.StatusOK {
			t.Fatalf("扩展写法 IPv6 提交返回 %d，body=%s", w.Code, w.Body.String())
		}

		var submission labmodels.SurveySubmission
		if err := store.DB.Order("id").First(&submission).Error; err != nil {
			t.Fatalf("读取提交失败: %v", err)
		}
		if submission.IP != "2001:db8::1" {
			t.Fatalf("提交 IP = %q，期望规范化后的 2001:db8::1", submission.IP)
		}

		if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": version, "answers": answers}, "[2001:db8::1]:2222"); w.Code != http.StatusConflict {
			t.Fatalf("同 IP 的压缩写法提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
		}

		w := do(t, guest, "GET", path, nil, "[2001:db8::1]:3333")
		if w.Code != http.StatusOK {
			t.Fatalf("获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
		}
		var fill fillJSON
		decodeData(t, w, &fill)
		if fill.Used != 1 || fill.CanSubmit {
			t.Fatalf("规范化后应按同一 IP 显示配额耗尽: %+v", fill)
		}
	})
}

func TestSurveyAccessControl(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)
	member := newRouter(t, newUser(t, perm_util.RoleBasic))

	site := createSurvey(t, admin, map[string]any{
		"title":      "站内问卷",
		"visibility": "site",
		"questions":  multipleChoiceQuestions(),
	})
	sitePath := "/lab-v1/survey/fill/" + site.PublicToken
	siteAnswers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o1"}},
	}

	if w := do(t, guest, "GET", sitePath, nil, ipOne); w.Code != http.StatusUnauthorized {
		t.Fatalf("游客获取站内问卷返回 %d，期望 401", w.Code)
	}
	if w := do(t, guest, "POST", sitePath+"/submissions", map[string]any{"version": site.Version, "answers": siteAnswers}, ipOne); w.Code != http.StatusUnauthorized {
		t.Fatalf("游客提交站内问卷返回 %d，期望 401", w.Code)
	}
	if w := do(t, member, "GET", sitePath, nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("登录用户获取站内问卷返回 %d，body=%s", w.Code, w.Body.String())
	}

	public := createSurvey(t, admin, map[string]any{
		"title":      "停用的公开问卷",
		"visibility": "public",
		"questions":  multipleChoiceQuestions(),
	})
	publicPath := "/lab-v1/survey/fill/" + public.PublicToken
	if w := do(t, admin, "PATCH", "/lab-v1/survey/"+fmt.Sprint(public.ID), map[string]any{"enabled": false}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("停用问卷返回 %d，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "GET", publicPath, nil, ipOne); w.Code != http.StatusForbidden {
		t.Fatalf("停用问卷获取返回 %d，期望 403", w.Code)
	}
	if w := do(t, guest, "POST", publicPath+"/submissions", map[string]any{"version": public.Version, "answers": siteAnswers}, ipOne); w.Code != http.StatusForbidden {
		t.Fatalf("停用问卷提交返回 %d，期望 403", w.Code)
	}

	// 基础角色不能创建问卷
	if w := do(t, member, "POST", "/lab-v1/survey", map[string]any{
		"title":     "越权问卷",
		"questions": multipleChoiceQuestions(),
	}, ipOne); w.Code != http.StatusForbidden {
		t.Fatalf("基础角色创建问卷返回 %d，期望 403，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyAnswerValidation(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "答案校验问卷",
		"visibility":      "public",
		"max_submissions": 100,
		"questions": []map[string]any{
			{
				"type": "single", "title": "单选", "required": true,
				"options": []map[string]any{
					{"label": "是"}, {"label": "否"}, {"label": "其它", "other": true},
				},
			},
			{
				"type": "multiple", "title": "多选", "required": true,
				"options": []map[string]any{
					{"label": "A"}, {"label": "B"},
					{"label": "其它", "other": true},
					{"label": "以上都不是", "exclusive": true},
				},
			},
			{"type": "text", "title": "备注", "required": true},
		},
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken

	valid := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o1"}},
		{"question_id": "q3", "text": "备注内容"},
	}

	cases := map[string][]map[string]any{
		"互斥项与其他选项同时选择": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o1", "o4"}},
			{"question_id": "q3", "text": "备注内容"},
		},
		"选择其它但不填文本": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o3"}},
			{"question_id": "q3", "text": "备注内容"},
		},
		"必答题缺失": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o1"}},
		},
		"未知选项": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o1", "o9"}},
			{"question_id": "q3", "text": "备注内容"},
		},
		"重复题目": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q1", "option_ids": []string{"o2"}},
			{"question_id": "q2", "option_ids": []string{"o1"}},
			{"question_id": "q3", "text": "备注内容"},
		},
		"重复选项": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o1", "o1"}},
			{"question_id": "q3", "text": "备注内容"},
		},
		"必答文本为空": {
			{"question_id": "q1", "option_ids": []string{"o1"}},
			{"question_id": "q2", "option_ids": []string{"o1"}},
			{"question_id": "q3", "text": "   "},
		},
		"单选多选": {
			{"question_id": "q1", "option_ids": []string{"o1", "o2"}},
			{"question_id": "q2", "option_ids": []string{"o1"}},
			{"question_id": "q3", "text": "备注内容"},
		},
	}

	for name, answers := range cases {
		w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 返回 %d，期望 400，body=%s", name, w.Code, w.Body.String())
		}
	}

	// 合法答案通过
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": valid}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("合法答案返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 填写页加载时取得的版本会固定下来；问卷此后升版不阻止该页面按原版本提交。
	w := do(t, guest, "GET", path, nil, ipTwo)
	if w.Code != http.StatusOK {
		t.Fatalf("更新前获取填写视图返回 %d，body=%s", w.Code, w.Body.String())
	}
	var loaded fillJSON
	decodeData(t, w, &loaded)
	if loaded.Version != created.Version {
		t.Fatalf("更新前填写版本 = %d，期望 %d", loaded.Version, created.Version)
	}

	w = do(t, admin, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{"title": "答案校验问卷 v2"}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("更新问卷返回 %d，body=%s", w.Code, w.Body.String())
	}
	var updated detailJSON
	decodeData(t, w, &updated)
	if updated.Version <= created.Version {
		t.Fatalf("更新后版本 = %d，期望大于 %d", updated.Version, created.Version)
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": loaded.Version, "answers": valid}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("按已加载版本提交返回 %d，body=%s", w.Code, w.Body.String())
	}
	var oldSubmission labmodels.SurveySubmission
	if err := store.DB.Order("id DESC").First(&oldSubmission).Error; err != nil {
		t.Fatalf("读取旧版本提交失败: %v", err)
	}
	var oldVersion labmodels.SurveyVersion
	if err := store.DB.Where("survey_id = ? AND version = ?", created.ID, created.Version).First(&oldVersion).Error; err != nil {
		t.Fatalf("读取首版失败: %v", err)
	}
	if oldSubmission.VersionID != oldVersion.ID {
		t.Fatalf("旧页面提交 version_id = %d，期望 %d", oldSubmission.VersionID, oldVersion.ID)
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": updated.Version, "answers": valid}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("新版本提交返回 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyCreateDisabled(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "未开放的问卷",
		"visibility":      "public",
		"enabled":         false,
		"max_submissions": 1,
		"questions":       multipleChoiceQuestions(),
	})
	if created.Enabled {
		t.Fatal("创建响应 enabled = true，期望 false")
	}

	var row labmodels.Survey
	if err := store.DB.First(&row, created.ID).Error; err != nil {
		t.Fatalf("读取问卷失败: %v", err)
	}
	if row.Enabled {
		t.Fatal("创建的停用状态未落库")
	}

	if w := do(t, guest, "GET", "/lab-v1/survey/fill/"+created.PublicToken, nil, ipOne); w.Code != http.StatusForbidden {
		t.Fatalf("停用问卷填写返回 %d，期望 403，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyOptionalQuestionBlank(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "选填题问卷",
		"visibility":      "public",
		"max_submissions": 1,
		"questions": []map[string]any{
			{
				"type": "single", "title": "单选", "required": true,
				"options": []map[string]any{{"label": "是"}, {"label": "否"}},
			},
			{"type": "text", "title": "备注", "required": false},
		},
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken

	// 前端按题目逐条提交时，选填题会带一个空答案对象。
	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{}, "text": "   "},
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("选填空答案返回 %d，期望 200，body=%s", w.Code, w.Body.String())
	}

	var submission labmodels.SurveySubmission
	if err := store.DB.Order("id").First(&submission).Error; err != nil {
		t.Fatalf("读取提交失败: %v", err)
	}
	var stored []labmodels.SurveyAnswer
	if err := json.Unmarshal([]byte(submission.Answers), &stored); err != nil {
		t.Fatalf("解析答案失败: %v", err)
	}
	if len(stored) != 1 || stored[0].QuestionID != "q1" {
		t.Fatalf("空答案应被丢弃，实际 %+v", stored)
	}
}

func TestSurveyQuotaAcrossVersions(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "跨版本配额",
		"visibility":      "public",
		"max_submissions": 1,
		"questions":       multipleChoiceQuestions(),
	})
	path := "/lab-v1/survey/fill/" + created.PublicToken
	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o1"}},
	}

	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": created.Version, "answers": answers}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("首次提交返回 %d，body=%s", w.Code, w.Body.String())
	}

	w := do(t, admin, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{"title": "跨版本配额 v2"}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("更新问卷返回 %d，body=%s", w.Code, w.Body.String())
	}
	var updated detailJSON
	decodeData(t, w, &updated)

	// 配额按身份统计，不随版本重置。
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": updated.Version, "answers": answers}, ipOne); w.Code != http.StatusConflict {
		t.Fatalf("跨版本第二次提交返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "POST", path+"/submissions", map[string]any{"version": updated.Version, "answers": answers}, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("换 IP 提交返回 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveyRotateToken(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":      "可轮换 token 的问卷",
		"visibility": "public",
		"questions":  multipleChoiceQuestions(),
	})
	oldPath := "/lab-v1/survey/fill/" + created.PublicToken

	if w := do(t, guest, "GET", oldPath, nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("轮换前填写返回 %d，body=%s", w.Code, w.Body.String())
	}

	w := do(t, admin, "POST", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/rotate-token", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("轮换返回 %d，body=%s", w.Code, w.Body.String())
	}
	var rotated detailJSON
	decodeData(t, w, &rotated)
	if rotated.PublicToken == created.PublicToken || len(rotated.PublicToken) != 32 {
		t.Fatalf("新 token 不符合预期: %q", rotated.PublicToken)
	}

	if w := do(t, guest, "GET", oldPath, nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("旧链接返回 %d，期望 404", w.Code)
	}
	if w := do(t, guest, "GET", "/lab-v1/survey/fill/"+rotated.PublicToken, nil, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("新链接填写返回 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestSurveySlugAccessAndLifecycle(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	guest := newRouter(t, nil)

	created := createSurvey(t, admin, map[string]any{
		"title":           "可通过 slug 访问的问卷",
		"visibility":      "public",
		"max_submissions": 2,
		"slug":            "Seatide_2026-feedback",
		"questions":       multipleChoiceQuestions(),
	})
	if created.Slug == nil || *created.Slug != "Seatide_2026-feedback" {
		t.Fatalf("创建后的 slug 不符合预期: %v", created.Slug)
	}

	tokenPath := "/lab-v1/survey/fill/" + created.PublicToken
	slugPath := "/lab-v1/survey/fill/" + *created.Slug
	for name, path := range map[string]string{"token": tokenPath, "slug": slugPath} {
		if w := do(t, guest, "GET", path, nil, ipOne); w.Code != http.StatusOK {
			t.Fatalf("通过 %s 获取问卷返回 %d，body=%s", name, w.Code, w.Body.String())
		}
	}

	answers := []map[string]any{
		{"question_id": "q1", "option_ids": []string{"o1"}},
		{"question_id": "q2", "option_ids": []string{"o1"}},
	}
	if w := do(t, guest, "POST", slugPath+"/submissions", map[string]any{
		"version": created.Version,
		"answers": answers,
	}, ipOne); w.Code != http.StatusOK {
		t.Fatalf("通过 slug 提交返回 %d，body=%s", w.Code, w.Body.String())
	}
	if w := do(t, guest, "GET", tokenPath, nil, ipTwo); w.Code != http.StatusOK {
		t.Fatalf("设置 slug 后 token 不应失效，返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 修改 slug 只影响别名，不产生内容版本；旧别名立即失效。
	w := do(t, admin, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{
		"slug": "new-feedback",
	}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("修改 slug 返回 %d，body=%s", w.Code, w.Body.String())
	}
	var updated detailJSON
	decodeData(t, w, &updated)
	if updated.Slug == nil || *updated.Slug != "new-feedback" || updated.Version != created.Version {
		t.Fatalf("修改 slug 后详情不符合预期: %+v", updated)
	}
	if w := do(t, guest, "GET", slugPath, nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("旧 slug 返回 %d，期望 404", w.Code)
	}
	if w := do(t, guest, "GET", "/lab-v1/survey/fill/new-feedback", nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("新 slug 填写返回 %d，body=%s", w.Code, w.Body.String())
	}

	// slug 全局唯一，包括与另一份问卷的 token 冲突。
	duplicate := map[string]any{
		"title":      "重复 slug",
		"visibility": "public",
		"slug":       "new-feedback",
		"questions":  multipleChoiceQuestions(),
	}
	if w := do(t, admin, "POST", "/lab-v1/survey", duplicate, ipOne); w.Code != http.StatusConflict {
		t.Fatalf("重复 slug 返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}
	duplicate["slug"] = created.PublicToken
	if w := do(t, admin, "POST", "/lab-v1/survey", duplicate, ipOne); w.Code != http.StatusConflict {
		t.Fatalf("与 token 冲突的 slug 返回 %d，期望 409，body=%s", w.Code, w.Body.String())
	}

	for _, invalid := range []string{"has space", "中文", "dot.slug", "slash/slug"} {
		body := map[string]any{
			"title":      "非法 slug",
			"visibility": "public",
			"slug":       invalid,
			"questions":  multipleChoiceQuestions(),
		}
		if w := do(t, admin, "POST", "/lab-v1/survey", body, ipOne); w.Code != http.StatusBadRequest {
			t.Fatalf("非法 slug %q 返回 %d，期望 400，body=%s", invalid, w.Code, w.Body.String())
		}
	}

	// 轮换 token 只影响原 token，slug 别名保持可用。
	w = do(t, admin, "POST", "/lab-v1/survey/"+fmt.Sprint(created.ID)+"/rotate-token", nil, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("带 slug 轮换 token 返回 %d，body=%s", w.Code, w.Body.String())
	}
	var rotated detailJSON
	decodeData(t, w, &rotated)
	if rotated.PublicToken == created.PublicToken || rotated.Slug == nil || *rotated.Slug != "new-feedback" {
		t.Fatalf("轮换 token 后 slug 不符合预期: %+v", rotated)
	}
	if w := do(t, guest, "GET", tokenPath, nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("轮换后的旧 token 返回 %d，期望 404", w.Code)
	}
	if w := do(t, guest, "GET", "/lab-v1/survey/fill/new-feedback", nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("轮换 token 后 slug 填写返回 %d，body=%s", w.Code, w.Body.String())
	}
	tokenPath = "/lab-v1/survey/fill/" + rotated.PublicToken

	// null 删除别名；原 token 仍可访问，已释放的别名可以再次使用。
	w = do(t, admin, "PATCH", "/lab-v1/survey/"+fmt.Sprint(created.ID), map[string]any{
		"slug": nil,
	}, ipOne)
	if w.Code != http.StatusOK {
		t.Fatalf("删除 slug 返回 %d，body=%s", w.Code, w.Body.String())
	}
	var cleared detailJSON
	decodeData(t, w, &cleared)
	if cleared.Slug != nil || cleared.Version != created.Version {
		t.Fatalf("删除 slug 后详情不符合预期: %+v", cleared)
	}
	if w := do(t, guest, "GET", "/lab-v1/survey/fill/new-feedback", nil, ipOne); w.Code != http.StatusNotFound {
		t.Fatalf("删除后的 slug 返回 %d，期望 404", w.Code)
	}
	if w := do(t, guest, "GET", tokenPath, nil, ipOne); w.Code != http.StatusOK {
		t.Fatalf("删除 slug 后 token 填写返回 %d，body=%s", w.Code, w.Body.String())
	}

	reused := createSurvey(t, admin, map[string]any{
		"title":      "复用 slug",
		"visibility": "public",
		"slug":       "new-feedback",
		"questions":  multipleChoiceQuestions(),
	})
	if reused.Slug == nil || *reused.Slug != "new-feedback" {
		t.Fatalf("释放后的 slug 未能复用: %v", reused.Slug)
	}
}

func TestSurveyBannedUserContinuesAsGuest(t *testing.T) {
	resetTables(t)
	admin := newRouter(t, newUser(t, perm_util.RoleOperator))
	created := createSurvey(t, admin, map[string]any{
		"title":           "公开问卷",
		"visibility":      "public",
		"max_submissions": 2,
		"questions":       multipleChoiceQuestions(),
	})

	user := newUser(t, perm_util.RoleBasic)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	if err := engine.SetTrustedProxies(nil); err != nil {
		t.Fatalf("设置可信代理失败: %v", err)
	}
	engine.GET("/seed", func(c *gin.Context) {
		session.Manager.Set(c, session_util.KeyUserId, user.ID)
		c.Status(http.StatusOK)
	})
	Bind(engine.Group("/lab-v1"))
	handler := session.Manager.LoadAndSave(engine)

	seed := httptest.NewRecorder()
	seedReq, _ := http.NewRequest("GET", "/seed", nil)
	handler.ServeHTTP(seed, seedReq)
	var cookie *http.Cookie
	for _, c := range seed.Result().Cookies() {
		if c.Name == session.CookieName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("未拿到 lab session cookie")
	}

	fillPath := "/lab-v1/survey/fill/" + created.PublicToken
	fill := func() int {
		req, _ := http.NewRequest("GET", fillPath, nil)
		req.RemoteAddr = ipOne
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}

	if code := fill(); code != http.StatusOK {
		t.Fatalf("登录用户填写返回 %d，期望 200", code)
	}

	if err := store.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("banned", true).Error; err != nil {
		t.Fatalf("封禁用户失败: %v", err)
	}

	// 封禁即强制登出：当前请求直接按游客继续，公开问卷无需重试。
	if code := fill(); code != http.StatusOK {
		t.Fatalf("封禁用户填写返回 %d，期望按游客返回 200", code)
	}
	// 旧 session 已失效，后续请求仍按游客放行。
	if code := fill(); code != http.StatusOK {
		t.Fatalf("强制登出后再次填写返回 %d，期望 200", code)
	}
}
