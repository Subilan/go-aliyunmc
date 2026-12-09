package survey

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultLimit           = 20
	maxLimit               = 100
	maxSubmissionPageLimit = 20
)

// CreateInput 是创建问卷的输入。标题、简介与题目构成首个版本快照。
type CreateInput struct {
	Title          string
	Description    string
	Visibility     string
	MaxSubmissions *int
	Enabled        *bool
	Skin           string
	Slug           string
	Questions      []labmodels.SurveyQuestionInput
	CreatedBy      uint
}

// UpdateInput 是更新问卷的输入，全部为指针：nil 表示不修改。
// 改动标题、简介或题目会产生新版本，其余字段只影响当前设置。
type UpdateInput struct {
	Title          *string
	Description    *string
	Visibility     *string
	MaxSubmissions *int
	Enabled        *bool
	Skin           *string
	// SlugSet 区分“未修改”和“删除 slug”；Slug 为 nil 且 SlugSet 为 true 时删除。
	Slug      *string
	SlugSet   bool
	Questions *[]labmodels.SurveyQuestionInput
}

// Detail 是问卷详情，Version 为返回内容对应的版本快照。
type Detail struct {
	ID             uint                       `json:"id"`
	Title          string                     `json:"title"`
	Description    string                     `json:"description"`
	CurrentVersion int64                      `json:"current_version"`
	Version        int64                      `json:"version"`
	Versions       []int64                    `json:"versions"`
	Visibility     labmodels.SurveyVisibility `json:"visibility"`
	MaxSubmissions int                        `json:"max_submissions"`
	Enabled        bool                       `json:"enabled"`
	Skin           labmodels.SurveySkin       `json:"skin"`
	PublicToken    string                     `json:"public_token"`
	Slug           *string                    `json:"slug"`
	Questions      []labmodels.SurveyQuestion `json:"questions"`
	CreatedAt      time.Time                  `json:"created_at"`
	UpdatedAt      time.Time                  `json:"updated_at"`
}

// Listed 是列表中的一行。
type Listed struct {
	ID              uint                       `json:"id"`
	Title           string                     `json:"title"`
	Description     string                     `json:"description"`
	Version         int64                      `json:"version"`
	Visibility      labmodels.SurveyVisibility `json:"visibility"`
	MaxSubmissions  int                        `json:"max_submissions"`
	Enabled         bool                       `json:"enabled"`
	Skin            labmodels.SurveySkin       `json:"skin"`
	PublicToken     string                     `json:"public_token"`
	Slug            *string                    `json:"slug"`
	SubmissionCount int64                      `json:"submission_count"`
	CreatedAt       time.Time                  `json:"created_at"`
	UpdatedAt       time.Time                  `json:"updated_at"`
}

// ListQuery 是列表的查询条件。
type ListQuery struct {
	Keyword string
	Enabled *bool
	Limit   int
	Offset  int
}

// versionTimestamp 返回版本发布时间戳（Unix 毫秒），并保证同一问卷的版本号严格递增。
func versionTimestamp(publishedAt time.Time, previous int64) int64 {
	timestamp := publishedAt.UnixMilli()
	if timestamp <= previous {
		return previous + 1
	}
	return timestamp
}

// listVersionTimestamps 返回问卷的全部版本发布时间戳，最新的在前。
func listVersionTimestamps(tx *gorm.DB, surveyID uint) ([]int64, error) {
	versions := make([]int64, 0)
	if err := tx.Model(&labmodels.SurveyVersion{}).
		Where("survey_id = ?", surveyID).
		Order("version DESC").
		Pluck("version", &versions).Error; err != nil {
		return nil, err
	}
	return versions, nil
}

// newPublicToken 生成 32 位十六进制填写 token。碰撞概率可忽略，
// 不做重试，唯一索引兜底。
func newPublicToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// newAvailablePublicToken 生成未与当前问卷 slug 冲突的 token。token 本身随机，
// 这里只是把命名空间碰撞从概率问题提升为显式检查。
func newAvailablePublicToken() (string, error) {
	for range 5 {
		token, err := newPublicToken()
		if err != nil {
			return "", err
		}
		var count int64
		if err := store.DB.Model(&labmodels.Survey{}).
			Where("public_token = ? OR slug = ?", token, token).
			Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return token, nil
		}
	}
	return "", h.HttpError(http.StatusInternalServerError, "生成问卷访问 token 失败")
}

// ensureSlugAvailable 检查 slug 是否被其它问卷占用，并避免与任意 token 形成
// 同一个访问标识。唯一索引仍是并发写入的最终保障。
func ensureSlugAvailable(tx *gorm.DB, surveyID uint, slug string) error {
	var count int64
	query := tx.Unscoped().Model(&labmodels.Survey{}).Where("slug = ?", slug)
	if surveyID != 0 {
		query = query.Where("id <> ?", surveyID)
	}
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return h.HttpError(http.StatusConflict, "slug 已被占用")
	}

	if err := tx.Model(&labmodels.Survey{}).
		Where("public_token = ?", slug).
		Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return h.HttpError(http.StatusConflict, "slug 不能与问卷 token 相同")
	}
	return nil
}

// friendlySlugError 将数据库唯一键错误转换为可直接展示的冲突提示。
func friendlySlugError(err error) error {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return h.HttpError(http.StatusConflict, "slug 已被占用")
	}
	return err
}

// normalizeVisibility 校验可见性；空字符串在创建时回落 site，更新时为非法。
func normalizeVisibility(raw string, fallback bool) (labmodels.SurveyVisibility, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if fallback {
			return labmodels.SurveyVisibilitySite, nil
		}
		return "", h.HttpError(http.StatusBadRequest, "可见性不能为空")
	}

	visibility := labmodels.SurveyVisibility(trimmed)
	if !visibility.IsValid() {
		return "", h.HttpError(http.StatusBadRequest, "可见性必须是 site 或 public")
	}
	return visibility, nil
}

// normalizeSkin 校验填写页皮肤；空字符串在创建时回落 heroui，更新时为非法。
func normalizeSkin(raw string, fallback bool) (labmodels.SurveySkin, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if fallback {
			return labmodels.SurveySkinHeroui, nil
		}
		return "", h.HttpError(http.StatusBadRequest, "皮肤不能为空")
	}

	skin := labmodels.SurveySkin(trimmed)
	if !skin.IsValid() {
		return "", h.HttpError(http.StatusBadRequest, "皮肤必须是 heroui 或 glass")
	}
	return skin, nil
}

// normalizeLimit 收敛分页大小。
func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}

// normalizeOffset 把负数偏移按 0 处理。
func normalizeOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}

// normalizeSubmissionLimit 为提交列表单独收敛页大小：每条提交都带完整答案，
// 页越大响应体越接近请求体上限。
func normalizeSubmissionLimit(limit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxSubmissionPageLimit {
		return maxSubmissionPageLimit
	}
	return limit
}

// Create 创建问卷并写入首个版本快照。
func Create(in CreateInput) (Detail, error) {
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return Detail{}, err
	}
	description, err := normalizeDescription(in.Description)
	if err != nil {
		return Detail{}, err
	}
	visibility, err := normalizeVisibility(in.Visibility, true)
	if err != nil {
		return Detail{}, err
	}
	skin, err := normalizeSkin(in.Skin, true)
	if err != nil {
		return Detail{}, err
	}
	maxSubmissions := 1
	if in.MaxSubmissions != nil {
		maxSubmissions = *in.MaxSubmissions
	}
	if maxSubmissions < 1 {
		return Detail{}, h.HttpError(http.StatusBadRequest, "最大提交次数必须大于 0")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	questions, err := normalizeQuestions(in.Questions)
	if err != nil {
		return Detail{}, err
	}
	normalizedSlug, err := normalizeSlug(in.Slug)
	if err != nil {
		return Detail{}, err
	}
	var slug *string
	if normalizedSlug != "" {
		slug = &normalizedSlug
	}
	token, err := newAvailablePublicToken()
	if err != nil {
		return Detail{}, err
	}

	var detail Detail
	err = store.DB.Transaction(func(tx *gorm.DB) error {
		if slug != nil {
			if err := ensureSlugAvailable(tx, 0, *slug); err != nil {
				return err
			}
		}
		publishedAt := time.Now()
		publishedVersion := publishedAt.UnixMilli()
		s := labmodels.Survey{
			Title:          title,
			Description:    description,
			Version:        publishedVersion,
			Visibility:     visibility,
			MaxSubmissions: maxSubmissions,
			Enabled:        enabled,
			Skin:           skin,
			PublicToken:    token,
			Slug:           slug,
			CreatedBy:      in.CreatedBy,
		}
		if err := tx.Create(&s).Error; err != nil {
			return friendlySlugError(err)
		}

		version := labmodels.SurveyVersion{
			SurveyID:    s.ID,
			Version:     publishedVersion,
			Title:       title,
			Description: description,
			CreatedBy:   in.CreatedBy,
			CreatedAt:   publishedAt,
		}
		if err := version.SetQuestions(questions); err != nil {
			return err
		}
		if err := tx.Create(&version).Error; err != nil {
			return err
		}

		detail = Detail{
			ID:             s.ID,
			Title:          title,
			Description:    description,
			CurrentVersion: publishedVersion,
			Version:        publishedVersion,
			Versions:       []int64{publishedVersion},
			Visibility:     visibility,
			MaxSubmissions: maxSubmissions,
			Enabled:        s.Enabled,
			Skin:           skin,
			PublicToken:    s.PublicToken,
			Slug:           s.Slug,
			Questions:      questions,
			CreatedAt:      s.CreatedAt,
			UpdatedAt:      s.UpdatedAt,
		}
		return nil
	})
	if err != nil {
		return Detail{}, err
	}

	return detail, nil
}

// Update 更新问卷。内容字段产生新版本，设置字段只更新 surveys 行。
func Update(id uint, in UpdateInput) (Detail, error) {
	if in.Title == nil && in.Description == nil && in.Visibility == nil &&
		in.MaxSubmissions == nil && in.Enabled == nil && in.Skin == nil &&
		!in.SlugSet && in.Questions == nil {
		return Detail{}, h.HttpError(http.StatusBadRequest, "没有需要修改的字段")
	}
	if in.MaxSubmissions != nil && *in.MaxSubmissions < 1 {
		return Detail{}, h.HttpError(http.StatusBadRequest, "最大提交次数必须大于 0")
	}
	var visibility labmodels.SurveyVisibility
	if in.Visibility != nil {
		normalized, err := normalizeVisibility(*in.Visibility, false)
		if err != nil {
			return Detail{}, err
		}
		visibility = normalized
	}
	var skin labmodels.SurveySkin
	if in.Skin != nil {
		normalized, err := normalizeSkin(*in.Skin, false)
		if err != nil {
			return Detail{}, err
		}
		skin = normalized
	}
	var nextSlug *string
	if in.SlugSet && in.Slug != nil {
		normalized, err := normalizeSlug(*in.Slug)
		if err != nil {
			return Detail{}, err
		}
		if normalized != "" {
			nextSlug = &normalized
		}
	}

	var detail Detail
	err := store.DB.Transaction(func(tx *gorm.DB) error {
		var s labmodels.Survey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; err != nil {
			return err
		}
		if in.SlugSet && nextSlug != nil {
			if err := ensureSlugAvailable(tx, s.ID, *nextSlug); err != nil {
				return err
			}
		}

		var current labmodels.SurveyVersion
		if err := tx.Where("survey_id = ? AND version = ?", s.ID, s.Version).First(&current).Error; err != nil {
			return err
		}

		if in.Title != nil || in.Description != nil || in.Questions != nil {
			publishedAt := time.Now()
			next := labmodels.SurveyVersion{
				SurveyID:    s.ID,
				Version:     versionTimestamp(publishedAt, s.Version),
				Title:       current.Title,
				Description: current.Description,
				// 未提供题目时复用当前版本的原始 JSON，避免丢失字段。
				Questions: current.Questions,
				CreatedBy: s.CreatedBy,
				CreatedAt: publishedAt,
			}
			if in.Title != nil {
				normalized, err := normalizeTitle(*in.Title)
				if err != nil {
					return err
				}
				next.Title = normalized
			}
			if in.Description != nil {
				normalized, err := normalizeDescription(*in.Description)
				if err != nil {
					return err
				}
				next.Description = normalized
			}
			if in.Questions != nil {
				questions, err := normalizeQuestions(*in.Questions)
				if err != nil {
					return err
				}
				if err := next.SetQuestions(questions); err != nil {
					return err
				}
			}

			// 内容没有实际变化时不产生新版本，避免作废正在进行的填写。
			if next.Title != current.Title || next.Description != current.Description || next.Questions != current.Questions {
				if err := tx.Create(&next).Error; err != nil {
					return err
				}

				s.Version = next.Version
				s.Title = next.Title
				s.Description = next.Description
				current = next
			}
		}

		if in.Visibility != nil {
			s.Visibility = visibility
		}
		if in.MaxSubmissions != nil {
			s.MaxSubmissions = *in.MaxSubmissions
		}
		if in.Enabled != nil {
			s.Enabled = *in.Enabled
		}
		if in.Skin != nil {
			s.Skin = skin
		}
		if in.SlugSet {
			s.Slug = nextSlug
		}
		if err := tx.Save(&s).Error; err != nil {
			return friendlySlugError(err)
		}

		versions, err := listVersionTimestamps(tx, s.ID)
		if err != nil {
			return err
		}
		built, err := buildDetail(&s, &current, versions)
		if err != nil {
			return err
		}
		detail = built
		return nil
	})
	if err != nil {
		return Detail{}, err
	}

	return detail, nil
}

// buildDetail 用 survey 的当前设置与给定版本快照拼出详情。
func buildDetail(s *labmodels.Survey, version *labmodels.SurveyVersion, versions []int64) (Detail, error) {
	questions, err := version.ParseQuestions()
	if err != nil {
		return Detail{}, err
	}

	return Detail{
		ID:             s.ID,
		Title:          version.Title,
		Description:    version.Description,
		CurrentVersion: s.Version,
		Version:        version.Version,
		Versions:       versions,
		Visibility:     s.Visibility,
		MaxSubmissions: s.MaxSubmissions,
		Enabled:        s.Enabled,
		Skin:           s.Skin,
		PublicToken:    s.PublicToken,
		Slug:           s.Slug,
		Questions:      questions,
		CreatedAt:      s.CreatedAt,
		UpdatedAt:      s.UpdatedAt,
	}, nil
}

// Get 读取问卷详情。version 为 0 时返回当前版本快照。
func Get(id uint, version int64) (Detail, error) {
	if version < 0 {
		return Detail{}, h.HttpError(http.StatusBadRequest, "版本号无效")
	}

	var detail Detail
	err := store.DB.Transaction(func(tx *gorm.DB) error {
		var s labmodels.Survey
		if err := tx.First(&s, id).Error; err != nil {
			return err
		}

		target := version
		if target == 0 {
			target = s.Version
		}

		var snapshot labmodels.SurveyVersion
		if err := tx.Where("survey_id = ? AND version = ?", s.ID, target).First(&snapshot).Error; err != nil {
			return err
		}

		versions, err := listVersionTimestamps(tx, s.ID)
		if err != nil {
			return err
		}
		built, err := buildDetail(&s, &snapshot, versions)
		if err != nil {
			return err
		}
		detail = built
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Detail{}, err
	}
	return detail, nil
}

// List 返回问卷分页列表与总数，并批量统计每份问卷的提交数。
func List(q ListQuery) ([]Listed, int64, error) {
	limit := normalizeLimit(q.Limit)
	offset := normalizeOffset(q.Offset)

	base := store.DB.Model(&labmodels.Survey{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		base = base.Where("title LIKE ?", "%"+keyword+"%")
	}
	if q.Enabled != nil {
		base = base.Where("enabled = ?", *q.Enabled)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	items := make([]Listed, 0)
	if total == 0 {
		return items, 0, nil
	}

	var rows []labmodels.Survey
	if err := base.
		Order("created_at DESC, id DESC").
		Limit(limit).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		return items, total, nil
	}

	ids := make([]uint, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ID)
	}

	var counts []struct {
		SurveyID uint
		Total    int64
	}
	if err := store.DB.Model(&labmodels.SurveySubmission{}).
		Select("survey_id, COUNT(*) AS total").
		Where("survey_id IN ?", ids).
		Group("survey_id").
		Scan(&counts).Error; err != nil {
		return nil, 0, err
	}
	countBySurvey := make(map[uint]int64, len(counts))
	for _, row := range counts {
		countBySurvey[row.SurveyID] = row.Total
	}

	for i := range rows {
		s := &rows[i]
		items = append(items, Listed{
			ID:              s.ID,
			Title:           s.Title,
			Description:     s.Description,
			Version:         s.Version,
			Visibility:      s.Visibility,
			MaxSubmissions:  s.MaxSubmissions,
			Enabled:         s.Enabled,
			Skin:            s.Skin,
			PublicToken:     s.PublicToken,
			Slug:            s.Slug,
			SubmissionCount: countBySurvey[s.ID],
			CreatedAt:       s.CreatedAt,
			UpdatedAt:       s.UpdatedAt,
		})
	}

	return items, total, nil
}

// RotateToken 生成新的公开填写 token 并返回最新详情。
// 旧链接立即失效，历史版本与提交不受影响。
func RotateToken(id uint) (Detail, error) {
	token, err := newAvailablePublicToken()
	if err != nil {
		return Detail{}, err
	}

	var detail Detail
	err = store.DB.Transaction(func(tx *gorm.DB) error {
		var s labmodels.Survey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; err != nil {
			return err
		}

		var current labmodels.SurveyVersion
		if err := tx.Where("survey_id = ? AND version = ?", s.ID, s.Version).First(&current).Error; err != nil {
			return err
		}

		s.PublicToken = token
		if err := tx.Save(&s).Error; err != nil {
			return err
		}

		versions, err := listVersionTimestamps(tx, s.ID)
		if err != nil {
			return err
		}
		built, err := buildDetail(&s, &current, versions)
		if err != nil {
			return err
		}
		detail = built
		return nil
	})
	if err != nil {
		return Detail{}, err
	}

	return detail, nil
}

// Delete 软删除问卷。版本与提交保留，历史数据仍可追溯。
func Delete(id uint) error {
	result := store.DB.Where("id = ?", id).Delete(&labmodels.Survey{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
