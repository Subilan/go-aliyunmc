// Package survey 实现问卷子系统：版本化的问卷定义、按填写者计数的提交、
// 以及公开 token 与站内登录两种访问方式。
package survey

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
)

const (
	maxTitleRunes         = 200
	maxDescriptionRunes   = 2000
	maxQuestionRunes      = 200
	maxOptionLabelRunes   = 200
	maxQuestions          = 100
	maxOptionsPerQuestion = 100
	maxTextAnswerRunes    = 5000
	maxOtherTextRunes     = 500
)

// normalizeTitle 去除首尾空白并校验标题长度。
func normalizeTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", h.HttpError(http.StatusBadRequest, "标题不能为空")
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return "", h.HttpError(http.StatusBadRequest, fmt.Sprintf("标题不能超过 %d 个字符", maxTitleRunes))
	}
	return title, nil
}

// normalizeDescription 去除首尾空白并校验简介长度；简介可以为空。
func normalizeDescription(raw string) (string, error) {
	description := strings.TrimSpace(raw)
	if utf8.RuneCountInString(description) > maxDescriptionRunes {
		return "", h.HttpError(http.StatusBadRequest, fmt.Sprintf("简介不能超过 %d 个字符", maxDescriptionRunes))
	}
	return description, nil
}

// normalizeQuestions 校验题目结构并重建服务端 ID（q1..qN、o1..oM），
// 客户端传入的 ID 一律忽略。
func normalizeQuestions(in []labmodels.SurveyQuestion) ([]labmodels.SurveyQuestion, error) {
	if len(in) == 0 {
		return nil, h.HttpError(http.StatusBadRequest, "问卷至少需要一道题")
	}
	if len(in) > maxQuestions {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目不能超过 %d 道", maxQuestions))
	}

	out := make([]labmodels.SurveyQuestion, 0, len(in))
	for i, question := range in {
		title := strings.TrimSpace(question.Title)
		if title == "" {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的标题不能为空", i+1))
		}
		if utf8.RuneCountInString(title) > maxQuestionRunes {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的标题不能超过 %d 个字符", i+1, maxQuestionRunes))
		}
		if !question.Type.IsValid() {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的题型无效", i+1))
		}

		normalized := labmodels.SurveyQuestion{
			ID:       fmt.Sprintf("q%d", i+1),
			Type:     question.Type,
			Title:    title,
			Required: question.Required,
		}

		if question.Type == labmodels.SurveyQuestionTypeText {
			if len(question.Options) > 0 {
				return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题是文本题，不能包含选项", i+1))
			}
			out = append(out, normalized)
			continue
		}

		if len(question.Options) < 2 {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题至少需要 2 个选项", i+1))
		}
		if len(question.Options) > maxOptionsPerQuestion {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的选项不能超过 %d 个", i+1, maxOptionsPerQuestion))
		}

		options := make([]labmodels.SurveyOption, 0, len(question.Options))
		otherCount := 0
		for j, option := range question.Options {
			label := strings.TrimSpace(option.Label)
			if label == "" {
				return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的第 %d 个选项内容不能为空", i+1, j+1))
			}
			if utf8.RuneCountInString(label) > maxOptionLabelRunes {
				return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题的第 %d 个选项不能超过 %d 个字符", i+1, j+1, maxOptionLabelRunes))
			}
			if option.Other {
				otherCount++
				if otherCount > 1 {
					return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("第 %d 题只能有一个“其它”选项", i+1))
				}
			}
			options = append(options, labmodels.SurveyOption{
				ID:        fmt.Sprintf("o%d", j+1),
				Label:     label,
				Other:     option.Other,
				Exclusive: option.Exclusive,
			})
		}
		normalized.Options = options
		out = append(out, normalized)
	}

	return out, nil
}

// normalizeAnswers 按题目定义校验并规范化答案：丢弃空答案、按题目顺序输出、
// 选项按题目中的顺序输出，返回的文本均已去除首尾空白。
func normalizeAnswers(questions []labmodels.SurveyQuestion, answers []labmodels.SurveyAnswer) ([]labmodels.SurveyAnswer, error) {
	byQuestion := make(map[string]*labmodels.SurveyQuestion, len(questions))
	for i := range questions {
		byQuestion[questions[i].ID] = &questions[i]
	}

	provided := make(map[string]labmodels.SurveyAnswer, len(answers))
	for _, answer := range answers {
		if _, ok := byQuestion[answer.QuestionID]; !ok {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("未知的题目 %q", answer.QuestionID))
		}
		if _, dup := provided[answer.QuestionID]; dup {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 重复作答", answer.QuestionID))
		}
		provided[answer.QuestionID] = answer
	}

	out := make([]labmodels.SurveyAnswer, 0, len(questions))
	for i := range questions {
		question := &questions[i]
		answer, answered := provided[question.ID]
		normalized, err := normalizeAnswer(question, answer, answered)
		if err != nil {
			return nil, err
		}
		if normalized != nil {
			out = append(out, *normalized)
		}
	}

	return out, nil
}

// normalizeAnswer 校验单题答案。返回 nil 表示该题未作答且不必作答，
// 这个答案会被丢弃。
func normalizeAnswer(question *labmodels.SurveyQuestion, answer labmodels.SurveyAnswer, answered bool) (*labmodels.SurveyAnswer, error) {
	text := strings.TrimSpace(answer.Text)
	empty := len(answer.OptionIDs) == 0 && text == ""

	if empty {
		if !answered && !question.Required {
			return nil, nil
		}
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 为必答题", question.Title))
	}

	switch question.Type {
	case labmodels.SurveyQuestionTypeText:
		return normalizeTextAnswer(question, answer, text)
	case labmodels.SurveyQuestionTypeSingle:
		return normalizeChoiceAnswer(question, answer, text, true)
	case labmodels.SurveyQuestionTypeMultiple:
		return normalizeChoiceAnswer(question, answer, text, false)
	default:
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 的题型无效", question.Title))
	}
}

// normalizeTextAnswer 校验文本题：不能带选项。
func normalizeTextAnswer(question *labmodels.SurveyQuestion, answer labmodels.SurveyAnswer, text string) (*labmodels.SurveyAnswer, error) {
	if len(answer.OptionIDs) > 0 {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 是文本题，不能选择选项", question.Title))
	}
	if utf8.RuneCountInString(text) > maxTextAnswerRunes {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 的回答不能超过 %d 个字符", question.Title, maxTextAnswerRunes))
	}
	return &labmodels.SurveyAnswer{QuestionID: question.ID, Text: text}, nil
}

// normalizeChoiceAnswer 校验选择题：选项存在、不重复、按题目顺序输出，
// 互斥项独占，其它项必须带补充文本。
func normalizeChoiceAnswer(question *labmodels.SurveyQuestion, answer labmodels.SurveyAnswer, text string, single bool) (*labmodels.SurveyAnswer, error) {
	byID := make(map[string]*labmodels.SurveyOption, len(question.Options))
	for i := range question.Options {
		byID[question.Options[i].ID] = &question.Options[i]
	}

	chosen := make(map[string]bool, len(answer.OptionIDs))
	for _, id := range answer.OptionIDs {
		if _, ok := byID[id]; !ok {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 包含未知选项 %q", question.Title, id))
		}
		if chosen[id] {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 的选项 %q 重复选择", question.Title, id))
		}
		chosen[id] = true
	}

	if single && len(chosen) != 1 {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 是单选题，只能选择 1 个选项", question.Title))
	}

	optionIDs := make([]string, 0, len(chosen))
	otherSelected := false
	exclusiveSelected := false
	for i := range question.Options {
		option := &question.Options[i]
		if !chosen[option.ID] {
			continue
		}
		if option.Exclusive {
			exclusiveSelected = true
		}
		if option.Other {
			otherSelected = true
		}
		optionIDs = append(optionIDs, option.ID)
	}

	if exclusiveSelected && len(optionIDs) > 1 {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 的“以上都不是”选项必须单独选择", question.Title))
	}

	if otherSelected {
		if text == "" {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 选择了“其它”，必须填写内容", question.Title))
		}
		if utf8.RuneCountInString(text) > maxOtherTextRunes {
			return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 的“其它”内容不能超过 %d 个字符", question.Title, maxOtherTextRunes))
		}
	} else if text != "" {
		return nil, h.HttpError(http.StatusBadRequest, fmt.Sprintf("题目 %q 未选择“其它”选项，不能填写补充内容", question.Title))
	}

	return &labmodels.SurveyAnswer{QuestionID: question.ID, OptionIDs: optionIDs, Text: text}, nil
}
