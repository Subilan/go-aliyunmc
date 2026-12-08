package survey

import (
	"net/http"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/ip_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FillView 是填写页所需的数据：当前版本的题目与剩余提交次数。
type FillView struct {
	ID                   uint                       `json:"id"`
	Title                string                     `json:"title"`
	Description          string                     `json:"description"`
	Version              int                        `json:"version"`
	Visibility           labmodels.SurveyVisibility `json:"visibility"`
	Skin                 labmodels.SurveySkin       `json:"skin"`
	Questions            []labmodels.SurveyQuestion `json:"questions"`
	MaxSubmissions       int                        `json:"max_submissions"`
	SubmissionsUsed      int                        `json:"submissions_used"`
	RemainingSubmissions int                        `json:"remaining_submissions"`
	CanSubmit            bool                       `json:"can_submit"`
}

// SubmissionView 是一条提交，Username 从用户表补齐（含已注销用户）。
type SubmissionView struct {
	ID          uint                     `json:"id"`
	Version     int                      `json:"version"`
	UserID      *uint                    `json:"user_id"`
	Username    string                   `json:"username"`
	IP          string                   `json:"ip"`
	Answers     []labmodels.SurveyAnswer `json:"answers"`
	SubmittedAt time.Time                `json:"submitted_at"`
}

// SubmissionResult 是提交成功后的回执。
type SubmissionResult struct {
	ID          uint      `json:"id"`
	SurveyID    uint      `json:"survey_id"`
	Version     int       `json:"version"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// SubmitInput 是一次提交。身份只按 IP 认定；User 仅用于记录提交者，不参与计次。
// IP 可以是带端口或 IPv6 zone 的原始值，Submit 会先规范化。
type SubmitInput struct {
	Token   string
	Version int
	Answers []labmodels.SurveyAnswer
	User    *models.User
	IP      string
}

// SubmissionsQuery 是提交列表的查询条件。Version 为 0 表示不过滤。
type SubmissionsQuery struct {
	SurveyID uint
	Version  int
	Limit    int
	Offset   int
}

// countByIP 统计同一 IP 对该问卷的提交次数。身份只按 IP 认定，登录与匿名提交
// 共享同一配额；计数覆盖问卷的所有版本。
func countByIP(tx *gorm.DB, surveyID uint, ip string) (int64, error) {
	var n int64
	err := tx.Model(&labmodels.SurveySubmission{}).
		Where("survey_id = ? AND ip = ?", surveyID, ip).
		Count(&n).Error
	if err != nil {
		return 0, err
	}
	return n, nil
}

// checkAccess 校验问卷是否可访问：停用返回 403，站内问卷要求登录。
func checkAccess(s *labmodels.Survey, user *models.User) error {
	if !s.Enabled {
		return h.HttpError(http.StatusForbidden, "问卷已停用")
	}
	if s.Visibility == labmodels.SurveyVisibilitySite && user == nil {
		return h.HttpError(http.StatusUnauthorized, "请先登录")
	}
	return nil
}

// GetFill 按 public_token 返回当前版本的填写视图与剩余次数。
// 剩余次数始终按请求 IP 统计，与是否登录无关；IP 会先规范化。
func GetFill(token string, user *models.User, ip string) (FillView, error) {
	ip = ip_util.Normalize(ip)
	var s labmodels.Survey
	if err := store.DB.Where("public_token = ?", token).First(&s).Error; err != nil {
		return FillView{}, err
	}
	if err := checkAccess(&s, user); err != nil {
		return FillView{}, err
	}

	var version labmodels.SurveyVersion
	if err := store.DB.Where("survey_id = ? AND version = ?", s.ID, s.Version).First(&version).Error; err != nil {
		return FillView{}, err
	}
	questions, err := version.ParseQuestions()
	if err != nil {
		return FillView{}, err
	}

	used, err := countByIP(store.DB, s.ID, ip)
	if err != nil {
		return FillView{}, err
	}

	return buildFillView(&s, &version, questions, used), nil
}

// buildFillView 组装填写视图。
func buildFillView(s *labmodels.Survey, version *labmodels.SurveyVersion, questions []labmodels.SurveyQuestion, used int64) FillView {
	remaining := s.MaxSubmissions - int(used)
	if remaining < 0 {
		remaining = 0
	}

	return FillView{
		ID:                   s.ID,
		Title:                version.Title,
		Description:          version.Description,
		Version:              version.Version,
		Visibility:           s.Visibility,
		Skin:                 s.Skin,
		Questions:            questions,
		MaxSubmissions:       s.MaxSubmissions,
		SubmissionsUsed:      int(used),
		RemainingSubmissions: remaining,
		CanSubmit:            remaining > 0,
	}
}

// Submit 提交答案。只接受当前版本；同一 IP 无论是否登录都共享次数限制。
// IP 会先规范化后再计次和存储。
func Submit(in SubmitInput) (SubmissionResult, error) {
	in.IP = ip_util.Normalize(in.IP)
	var result SubmissionResult
	err := store.DB.Transaction(func(tx *gorm.DB) error {
		var s labmodels.Survey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("public_token = ?", in.Token).
			First(&s).Error; err != nil {
			return err
		}
		if err := checkAccess(&s, in.User); err != nil {
			return err
		}
		if in.Version != s.Version {
			return h.HttpError(http.StatusConflict, "问卷已更新，请刷新后重新填写")
		}

		var version labmodels.SurveyVersion
		if err := tx.Where("survey_id = ? AND version = ?", s.ID, s.Version).First(&version).Error; err != nil {
			return err
		}
		questions, err := version.ParseQuestions()
		if err != nil {
			return err
		}
		answers, err := normalizeAnswers(questions, in.Answers)
		if err != nil {
			return err
		}

		used, err := countByIP(tx, s.ID, in.IP)
		if err != nil {
			return err
		}
		if used >= int64(s.MaxSubmissions) {
			return h.HttpError(http.StatusConflict, "已达到最大提交次数")
		}

		submission := labmodels.SurveySubmission{
			SurveyID:  s.ID,
			VersionID: version.ID,
			IP:        in.IP,
			CreatedAt: time.Now(),
		}
		if in.User != nil {
			userID := in.User.ID
			submission.UserID = &userID
		}
		if err := submission.SetAnswers(answers); err != nil {
			return err
		}
		if err := tx.Create(&submission).Error; err != nil {
			return err
		}

		result = SubmissionResult{
			ID:          submission.ID,
			SurveyID:    s.ID,
			Version:     version.Version,
			SubmittedAt: submission.CreatedAt,
		}
		return nil
	})
	if err != nil {
		return SubmissionResult{}, err
	}

	return result, nil
}

// ListSubmissions 返回提交分页列表与总数。Version 为 0 时不过滤版本。
func ListSubmissions(q SubmissionsQuery) ([]SubmissionView, int64, error) {
	var s labmodels.Survey
	if err := store.DB.First(&s, q.SurveyID).Error; err != nil {
		return nil, 0, err
	}
	if q.Version < 0 {
		return nil, 0, h.HttpError(http.StatusBadRequest, "版本号无效")
	}

	base := store.DB.Model(&labmodels.SurveySubmission{}).Where("survey_id = ?", s.ID)
	versionIDs := make(map[uint]int)
	if q.Version > 0 {
		var version labmodels.SurveyVersion
		if err := store.DB.Where("survey_id = ? AND version = ?", s.ID, q.Version).First(&version).Error; err != nil {
			return nil, 0, err
		}
		base = base.Where("version_id = ?", version.ID)
		versionIDs[version.ID] = version.Version
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	items := make([]SubmissionView, 0)
	if total == 0 {
		return items, 0, nil
	}

	var rows []labmodels.SurveySubmission
	if err := base.
		Order("id DESC").
		Limit(normalizeSubmissionLimit(q.Limit)).
		Offset(normalizeOffset(q.Offset)).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		return items, total, nil
	}

	missingVersionIDs := make([]uint, 0)
	userIDs := make([]uint, 0)
	for i := range rows {
		if _, ok := versionIDs[rows[i].VersionID]; !ok {
			missingVersionIDs = append(missingVersionIDs, rows[i].VersionID)
		}
		if rows[i].UserID != nil {
			userIDs = append(userIDs, *rows[i].UserID)
		}
	}

	if len(missingVersionIDs) > 0 {
		var versions []labmodels.SurveyVersion
		if err := store.DB.Select("id", "version").Where("id IN ?", missingVersionIDs).Find(&versions).Error; err != nil {
			return nil, 0, err
		}
		for _, version := range versions {
			versionIDs[version.ID] = version.Version
		}
	}

	usernames := make(map[uint]string, len(userIDs))
	if len(userIDs) > 0 {
		var users []models.User
		if err := store.DB.Unscoped().Select("id", "username").Where("id IN ?", userIDs).Find(&users).Error; err != nil {
			return nil, 0, err
		}
		for _, user := range users {
			usernames[user.ID] = user.Username
		}
	}

	for i := range rows {
		row := &rows[i]
		answers, err := row.ParseAnswers()
		if err != nil {
			return nil, 0, err
		}
		view := SubmissionView{
			ID:          row.ID,
			Version:     versionIDs[row.VersionID],
			UserID:      row.UserID,
			IP:          row.IP,
			Answers:     answers,
			SubmittedAt: row.CreatedAt,
		}
		if row.UserID != nil {
			view.Username = usernames[*row.UserID]
		}
		items = append(items, view)
	}

	return items, total, nil
}
