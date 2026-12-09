package labmodels

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// Survey 是问卷的当前状态。标题、简介、版本号是当前版本的缓存，
// 真正的题目快照存在 SurveyVersion 里：每次内容变更产生一个新版本，
// 提交只绑定到当时的版本，历史答案不会因后续编辑失去题目结构。
type Survey struct {
	ID             uint             `gorm:"primaryKey" json:"id"`
	CreatedAt      time.Time        `gorm:"not null" json:"created_at"`
	UpdatedAt      time.Time        `gorm:"not null" json:"updated_at"`
	DeletedAt      gorm.DeletedAt   `gorm:"index" json:"-"`
	Title          string           `gorm:"size:200;not null" json:"title"`
	Description    string           `gorm:"type:text;not null" json:"description"`
	Version        int64            `gorm:"not null" json:"version"`
	Visibility     SurveyVisibility `gorm:"size:16;not null;default:'site'" json:"visibility"`
	MaxSubmissions int              `gorm:"not null;default:1" json:"max_submissions"`
	Enabled        bool             `gorm:"not null;index:idx_surveys_enabled" json:"enabled"`
	Skin           SurveySkin       `gorm:"size:16;not null;default:'heroui'" json:"skin"`
	PublicToken    string           `gorm:"size:32;not null;uniqueIndex:idx_surveys_public_token" json:"public_token"`
	// Slug 是可选的语义化访问别名。使用 NULL 表示未设置，以便多个问卷都不设置 slug；
	// 非空值由唯一索引保证不可重复。
	Slug      *string `gorm:"size:64;uniqueIndex:idx_surveys_slug" json:"slug"`
	CreatedBy uint    `gorm:"not null" json:"created_by"`
}

// SurveyVersion 是问卷某一版本的不可变快照。Questions 是 JSON 数组，
// 结构变化只需改 JSON 类型，不需要改表。
type SurveyVersion struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	SurveyID    uint      `gorm:"not null;uniqueIndex:idx_survey_versions_survey_version,priority:1" json:"survey_id"`
	Version     int64     `gorm:"not null;uniqueIndex:idx_survey_versions_survey_version,priority:2" json:"version"`
	Title       string    `gorm:"size:200;not null" json:"title"`
	Description string    `gorm:"type:text;not null" json:"description"`
	Questions   string    `gorm:"type:longtext;not null" json:"-"`
	CreatedBy   uint      `gorm:"not null" json:"created_by"`
	CreatedAt   time.Time `gorm:"not null" json:"created_at"`
}

// SurveySubmission 是一次提交。配额按 IP 与登录账号统计：同一 IP 的登录与匿名
// 提交共享配额，同一账号在不同 IP 下也共享配额；UserID 同时参与计次。
type SurveySubmission struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	SurveyID  uint           `gorm:"not null;index:idx_survey_submissions_survey_user,priority:1;index:idx_survey_submissions_survey_ip,priority:1" json:"survey_id"`
	VersionID uint           `gorm:"not null;index:idx_survey_submissions_version_id" json:"version_id"`
	UserID    *uint          `gorm:"index:idx_survey_submissions_survey_user,priority:2" json:"user_id"`
	IP        string         `gorm:"size:45;not null;default:'';index:idx_survey_submissions_survey_ip,priority:2" json:"ip"`
	Answers   string         `gorm:"type:longtext;not null" json:"-"`
	CreatedAt time.Time      `gorm:"not null" json:"created_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// SurveyVisibility 决定谁能填写问卷。
type SurveyVisibility string

const (
	// SurveyVisibilitySite 要求填写者登录站内账号。
	SurveyVisibilitySite SurveyVisibility = "site"
	// SurveyVisibilityPublic 允许匿名访客填写，匿名按 IP、登录按 IP 与账号计次。
	SurveyVisibilityPublic SurveyVisibility = "public"
)

// IsValid 判断可见性取值是否受支持。
func (v SurveyVisibility) IsValid() bool {
	return v == SurveyVisibilitySite || v == SurveyVisibilityPublic
}

// SurveySkin 是填写页的外观皮肤。
type SurveySkin string

const (
	// SurveySkinHeroui 使用玩家中心的 HeroUI 主题。
	SurveySkinHeroui SurveySkin = "heroui"
	// SurveySkinGlass 使用官网风格的玻璃拟态皮肤。
	SurveySkinGlass SurveySkin = "glass"
)

// IsValid 判断皮肤取值是否受支持。
func (s SurveySkin) IsValid() bool {
	return s == SurveySkinHeroui || s == SurveySkinGlass
}

// SurveyQuestionType 是题目类型。
type SurveyQuestionType string

const (
	SurveyQuestionTypeSingle   SurveyQuestionType = "single"
	SurveyQuestionTypeMultiple SurveyQuestionType = "multiple"
	SurveyQuestionTypeText     SurveyQuestionType = "text"
)

// IsValid 判断题目类型是否受支持。
func (t SurveyQuestionType) IsValid() bool {
	switch t {
	case SurveyQuestionTypeSingle, SurveyQuestionTypeMultiple, SurveyQuestionTypeText:
		return true
	default:
		return false
	}
}

// SurveyOption 是一个选项。Other 表示选中后必须补充文本（“其它”）；
// Exclusive 表示与其他选项互斥（例如“以上都不是”）。
type SurveyOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Other     bool   `json:"other"`
	Exclusive bool   `json:"exclusive"`
}

// SurveyQuestion 是一道题。text 题不使用 Options，并可使用 Regex、
// MinLength、MaxLength 与 Multiline 控制文本回答的校验和展示方式。
type SurveyQuestion struct {
	ID        string             `json:"id"`
	Type      SurveyQuestionType `json:"type"`
	Title     string             `json:"title"`
	Required  bool               `json:"required"`
	Regex     string             `json:"regex"`
	MinLength int                `json:"min_length"`
	MaxLength int                `json:"max_length"`
	Multiline bool               `json:"multiline"`
	Options   []SurveyOption     `json:"options,omitempty"`
}

// SurveyQuestionInput 是创建或更新问卷时提交的题目。文本题约束使用指针，
// 以便区分“未提供”和显式的零值，并在归一化时填入默认值。
type SurveyQuestionInput struct {
	ID        string             `json:"id"`
	Type      SurveyQuestionType `json:"type"`
	Title     string             `json:"title"`
	Required  bool               `json:"required"`
	Regex     string             `json:"regex"`
	MinLength *int               `json:"min_length"`
	MaxLength *int               `json:"max_length"`
	Multiline *bool              `json:"multiline"`
	Options   []SurveyOption     `json:"options,omitempty"`
}

// SurveyAnswer 是对一道题的回答。文本题只用 Text；选择题只用 OptionIDs，
// 选中其它项时 Text 存补充内容。
type SurveyAnswer struct {
	QuestionID string   `json:"question_id"`
	OptionIDs  []string `json:"option_ids,omitempty"`
	Text       string   `json:"text,omitempty"`
}

// ParseQuestions 从 JSON 字符串解析题目列表。
func (v *SurveyVersion) ParseQuestions() ([]SurveyQuestion, error) {
	var questions []SurveyQuestion
	if v.Questions == "" {
		return []SurveyQuestion{}, nil
	}
	if err := json.Unmarshal([]byte(v.Questions), &questions); err != nil {
		return nil, err
	}
	if questions == nil {
		return []SurveyQuestion{}, nil
	}
	return questions, nil
}

// SetQuestions 把题目列表序列化为 JSON 存入 Questions。
func (v *SurveyVersion) SetQuestions(questions []SurveyQuestion) error {
	b, err := json.Marshal(questions)
	if err != nil {
		return err
	}
	v.Questions = string(b)
	return nil
}

// ParseAnswers 从 JSON 字符串解析答案列表。
func (s *SurveySubmission) ParseAnswers() ([]SurveyAnswer, error) {
	var answers []SurveyAnswer
	if s.Answers == "" {
		return []SurveyAnswer{}, nil
	}
	if err := json.Unmarshal([]byte(s.Answers), &answers); err != nil {
		return nil, err
	}
	if answers == nil {
		return []SurveyAnswer{}, nil
	}
	return answers, nil
}

// SetAnswers 把答案列表序列化为 JSON 存入 Answers。
func (s *SurveySubmission) SetAnswers(answers []SurveyAnswer) error {
	b, err := json.Marshal(answers)
	if err != nil {
		return err
	}
	s.Answers = string(b)
	return nil
}
