package portalonboarding

import (
	"errors"
	"time"
)

// ErrNotFound means the user has not persisted onboarding state yet.
var ErrNotFound = errors.New("portal onboarding progress not found")

// StepKey identifies one canonical onboarding step.
type StepKey string

const (
	StepAccountMFA       StepKey = "account_mfa"
	StepDesktopClient    StepKey = "desktop_client"
	StepLaunchFirstApp   StepKey = "launch_first_app"
	StepMeetHeya         StepKey = "meet_heya"
	StepWorkspaceHosting StepKey = "workspace_hosting"
)

// VerificationSource records whether completion came from observed signals or
// an explicit user acknowledgement.
type VerificationSource string

const (
	VerificationSystem VerificationSource = "system"
	VerificationManual VerificationSource = "manual"
)

// StepDefinition is the static presentation and routing definition for a step.
type StepDefinition struct {
	Key         StepKey
	Title       string
	Description string
	ActionLabel string
	ActionPath  string
	Optional    bool
}

// CanonicalStepDefinitions returns the five onboarding steps in portal order.
func CanonicalStepDefinitions() []StepDefinition {
	return []StepDefinition{
		{
			Key:         StepAccountMFA,
			Title:       "开启多因素认证",
			Description: "为账户启用 MFA 或通行密钥，保护企业应用与个人助手。",
			ActionLabel: "配置安全认证",
			ActionPath:  "/portal/profile?tab=security",
			Optional:    false,
		},
		{
			Key:         StepDesktopClient,
			Title:       "安装并登录 Soha App 桌面端入网",
			Description: "安装桌面客户端并登录，让工作区设备获得统一入网能力。",
			ActionLabel: "管理我的设备",
			ActionPath:  "/portal/profile?tab=devices",
			Optional:    false,
		},
		{
			Key:         StepLaunchFirstApp,
			Title:       "访问首个企业应用或同事作品",
			Description: "从门户打开一个企业应用，或体验同事分享的工作区作品。",
			ActionLabel: "浏览应用",
			ActionPath:  "/portal/colleague-works",
			Optional:    false,
		},
		{
			Key:         StepMeetHeya,
			Title:       "唤醒个人助手 Heya 协作空间",
			Description: "与 Heya 开始一次协作，探索个人助手带来的工作方式。",
			ActionLabel: "打开 Heya",
			ActionPath:  "/heya",
			Optional:    true,
		},
		{
			Key:         StepWorkspaceHosting,
			Title:       "体验工作区应用托管或统一收件箱",
			Description: "发布或浏览一个托管应用，并体验统一收件箱的协作入口。",
			ActionLabel: "查看我的作品",
			ActionPath:  "/portal/my-apps",
			Optional:    true,
		},
	}
}

// Valid reports whether the key belongs to the canonical step set.
func (key StepKey) Valid() bool {
	switch key {
	case StepAccountMFA, StepDesktopClient, StepLaunchFirstApp, StepMeetHeya, StepWorkspaceHosting:
		return true
	default:
		return false
	}
}

// ManualEligible reports whether the user may mark the step without a system
// signal. MFA must be proven by the identity system.
func (key StepKey) ManualEligible() bool {
	return key.Valid() && key != StepAccountMFA
}

// Progress is the durable per-user onboarding state.
type Progress struct {
	UserID         string
	Dismissed      bool
	CompletedSteps map[StepKey]time.Time
	UpdatedAt      time.Time
}

// Step is the computed view of one onboarding step.
type Step struct {
	Key                StepKey
	Title              string
	Description        string
	Completed          bool
	VerificationSource VerificationSource
	ActionLabel        string
	ActionPath         string
	Optional           bool
	CompletedAt        *time.Time
}

// Checklist is the computed onboarding view returned to the portal.
type Checklist struct {
	Dismissed      bool
	CompletedCount int
	TotalCount     int
	AllCompleted   bool
	Steps          []Step
	UpdatedAt      time.Time
}

// StateInput carries a partial update from the portal.
type StateInput struct {
	Dismissed         bool
	ResetDismissed    bool
	MarkStepCompleted StepKey
}
