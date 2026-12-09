package survey_routes

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/turnstile"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mid"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/survey"

	"github.com/gin-gonic/gin"
)

// Bind 注册问卷路由。管理组要求 operator 权限；填写组只要求可选登录，
// 站内问卷的登录要求由 service 按 visibility 判断。
func Bind(router *gin.RouterGroup) {
	admin := router.Group("")
	admin.Use(mid.Auth())
	admin.Use(mid.Perm())
	{
		admin.GET("/survey", h.Q(HandleList))
		admin.POST("/survey", h.B(HandleCreate))
		admin.GET("/survey/:id", h.Q(HandleDetail))
		admin.PATCH("/survey/:id", h.B(HandleUpdate))
		admin.DELETE("/survey/:id", h.G(HandleDelete))
		admin.POST("/survey/:id/rotate-token", h.G(HandleRotateToken))
		admin.GET("/survey/:id/submissions", h.Q(HandleSubmissions))
		admin.DELETE("/survey/:id/submissions/:submission_id", h.G(HandleDeleteSubmission))
	}

	fill := router.Group("")
	fill.Use(mid.OptionalAuth())
	{
		fill.GET("/survey/fill/:identifier", h.G(HandleFill))
		fill.POST("/survey/fill/:identifier/submissions", h.B(HandleSubmit))
	}
}

type listQuery struct {
	Keyword string `form:"keyword"`
	Enabled *bool  `form:"enabled"`
	Limit   int    `form:"limit"`
	Offset  int    `form:"offset"`
}

type listResult struct {
	Items []survey.Listed `json:"items"`
	Total int64           `json:"total"`
}

type submissionListResult struct {
	Items []survey.SubmissionView `json:"items"`
	Total int64                   `json:"total"`
}

// HandleList 返回问卷分页列表。
func HandleList(q listQuery, c *gin.Context) (any, error) {
	items, total, err := survey.List(survey.ListQuery{
		Keyword: q.Keyword,
		Enabled: q.Enabled,
		Limit:   q.Limit,
		Offset:  q.Offset,
	})
	if err != nil {
		return nil, err
	}
	return listResult{Items: items, Total: total}, nil
}

type createRequest struct {
	Title          string                          `json:"title"`
	Description    string                          `json:"description"`
	Visibility     string                          `json:"visibility"`
	MaxSubmissions *int                            `json:"max_submissions"`
	Enabled        *bool                           `json:"enabled"`
	Skin           string                          `json:"skin"`
	Slug           string                          `json:"slug"`
	Questions      []labmodels.SurveyQuestionInput `json:"questions"`
}

// HandleCreate 创建问卷，返回首个时间戳版本详情。
func HandleCreate(req createRequest, c *gin.Context) (any, error) {
	user, ok := context_util.GetUser(c)
	if !ok {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	detail, err := survey.Create(survey.CreateInput{
		Title:          req.Title,
		Description:    req.Description,
		Visibility:     req.Visibility,
		MaxSubmissions: req.MaxSubmissions,
		Enabled:        req.Enabled,
		Skin:           req.Skin,
		Slug:           req.Slug,
		Questions:      req.Questions,
		CreatedBy:      user.ID,
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}

type detailQuery struct {
	Version int64 `form:"version"`
}

// HandleDetail 返回问卷详情；version=0 或缺省时返回当前版本快照。
func HandleDetail(q detailQuery, c *gin.Context) (any, error) {
	id, err := paramID(c)
	if err != nil {
		return nil, err
	}

	detail, err := survey.Get(id, q.Version)
	if err != nil {
		return nil, err
	}
	return detail, nil
}

type updateRequest struct {
	Title          *string                          `json:"title"`
	Description    *string                          `json:"description"`
	Visibility     *string                          `json:"visibility"`
	MaxSubmissions *int                             `json:"max_submissions"`
	Enabled        *bool                            `json:"enabled"`
	Skin           *string                          `json:"skin"`
	Slug           nullableString                   `json:"slug"`
	Questions      *[]labmodels.SurveyQuestionInput `json:"questions"`
}

// nullableString 区分 JSON 字段缺省、字符串值和 null：缺省表示不修改，
// null 表示删除 slug，字符串空值也按删除处理。
type nullableString struct {
	Set   bool
	Value *string
}

func (s *nullableString) UnmarshalJSON(data []byte) error {
	s.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		s.Value = nil
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	s.Value = &value
	return nil
}

// HandleUpdate 更新问卷。内容字段变更会产生新版本。
func HandleUpdate(req updateRequest, c *gin.Context) (any, error) {
	id, err := paramID(c)
	if err != nil {
		return nil, err
	}

	detail, err := survey.Update(id, survey.UpdateInput{
		Title:          req.Title,
		Description:    req.Description,
		Visibility:     req.Visibility,
		MaxSubmissions: req.MaxSubmissions,
		Enabled:        req.Enabled,
		Skin:           req.Skin,
		Slug:           req.Slug.Value,
		SlugSet:        req.Slug.Set,
		Questions:      req.Questions,
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}

// HandleDelete 软删除问卷。
func HandleDelete(c *gin.Context) (any, error) {
	id, err := paramID(c)
	if err != nil {
		return nil, err
	}
	if err := survey.Delete(id); err != nil {
		return nil, err
	}
	return nil, nil
}

// HandleRotateToken 轮换公开填写 token，旧链接立即失效。
func HandleRotateToken(c *gin.Context) (any, error) {
	id, err := paramID(c)
	if err != nil {
		return nil, err
	}

	detail, err := survey.RotateToken(id)
	if err != nil {
		return nil, err
	}
	return detail, nil
}

type submissionsQuery struct {
	Version int64 `form:"version"`
	Limit   int   `form:"limit"`
	Offset  int   `form:"offset"`
}

// HandleSubmissions 返回某份问卷的提交分页列表。
func HandleSubmissions(q submissionsQuery, c *gin.Context) (any, error) {
	id, err := paramID(c)
	if err != nil {
		return nil, err
	}

	items, total, err := survey.ListSubmissions(survey.SubmissionsQuery{
		SurveyID: id,
		Version:  q.Version,
		Limit:    q.Limit,
		Offset:   q.Offset,
	})
	if err != nil {
		return nil, err
	}
	return submissionListResult{Items: items, Total: total}, nil
}

// HandleDeleteSubmission 软删除某份问卷下的一条提交。
func HandleDeleteSubmission(c *gin.Context) (any, error) {
	surveyID, err := paramID(c)
	if err != nil {
		return nil, err
	}
	submissionID, ok := context_util.ParamUint(c, "submission_id")
	if !ok {
		return nil, h.HttpError(http.StatusNotFound, "无效的提交 id")
	}
	if err := survey.DeleteSubmission(surveyID, submissionID); err != nil {
		return nil, err
	}
	return nil, nil
}

// HandleFill 按 token 或 slug 返回当前版本题目与剩余提交次数。
func HandleFill(c *gin.Context) (any, error) {
	user, ok := context_util.GetUser(c)
	if !ok {
		user = nil
	}
	view, err := survey.GetFill(c.Param("identifier"), user, c.ClientIP())
	if err != nil {
		return nil, err
	}
	return view, nil
}

type submitRequest struct {
	Version             int64                    `json:"version"`
	Answers             []labmodels.SurveyAnswer `json:"answers"`
	CFTurnstileResponse string                   `json:"cf-turnstile-response"`
}

// HandleSubmit 提交答案。登录状态影响可见性与是否记录 user_id；计次按 IP 与登录账号
// 两个维度共享配额。
func HandleSubmit(req submitRequest, c *gin.Context) (any, error) {
	if err := turnstile.VerifyRequest(c, req.CFTurnstileResponse, "survey_submit"); err != nil {
		return nil, err
	}

	user, ok := context_util.GetUser(c)
	if !ok {
		user = nil
	}

	result, err := survey.Submit(survey.SubmitInput{
		Identifier: c.Param("identifier"),
		Version:    req.Version,
		Answers:    req.Answers,
		User:       user,
		IP:         c.ClientIP(),
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// paramID 解析路径中的问卷 ID。
func paramID(c *gin.Context) (uint, error) {
	id, ok := context_util.ParamUint(c, "id")
	if !ok {
		return 0, h.HttpError(http.StatusNotFound, "无效的 id")
	}
	return id, nil
}
