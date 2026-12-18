package domain

type TriggerKind string

const (
	TriggerFileChange TriggerKind = "file_change"
	TriggerSchedule   TriggerKind = "schedule"
	TriggerManual     TriggerKind = "manual"
)

func (k TriggerKind) Valid() bool {
	switch k {
	case TriggerFileChange, TriggerSchedule, TriggerManual:
		return true
	default:
		return false
	}
}

type ChannelCategory string

const (
	CategoryEmail   ChannelCategory = "email"
	CategoryWebhook ChannelCategory = "webhook"
	CategoryIM      ChannelCategory = "im"
	CategoryStorage ChannelCategory = "storage"
)

func (c ChannelCategory) Valid() bool {
	switch c {
	case CategoryEmail, CategoryWebhook, CategoryIM, CategoryStorage:
		return true
	default:
		return false
	}
}

type ChannelDriver string

const (
	DriverSMTP     ChannelDriver = "smtp"
	DriverResend   ChannelDriver = "resend"
	DriverSendGrid ChannelDriver = "sendgrid"
	DriverMailgun  ChannelDriver = "mailgun"
	DriverHTTPMail ChannelDriver = "http_mail"
	DriverWebhook  ChannelDriver = "webhook"
	DriverSlack    ChannelDriver = "slack"
	DriverDiscord  ChannelDriver = "discord"
	DriverTelegram ChannelDriver = "telegram"
	DriverDingTalk ChannelDriver = "dingtalk"
	DriverFeishu   ChannelDriver = "feishu"
	DriverS3       ChannelDriver = "s3"
)

func (d ChannelDriver) Category() ChannelCategory {
	switch d {
	case DriverSMTP, DriverResend, DriverSendGrid, DriverMailgun, DriverHTTPMail:
		return CategoryEmail
	case DriverWebhook:
		return CategoryWebhook
	case DriverSlack, DriverDiscord, DriverTelegram, DriverDingTalk, DriverFeishu:
		return CategoryIM
	case DriverS3:
		return CategoryStorage
	default:
		return ""
	}
}

type DeliveryStatus string

const (
	DeliveryStaged    DeliveryStatus = "staged"
	DeliveryPending   DeliveryStatus = "pending"
	DeliveryRunning   DeliveryStatus = "running"
	DeliverySucceeded DeliveryStatus = "succeeded"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliveryCanceled  DeliveryStatus = "canceled"
)

type TemplateMode string

const (
	TemplateModeBlocks     TemplateMode = "blocks"
	TemplateModeMarkdown   TemplateMode = "markdown"
	TemplateModeHTML       TemplateMode = "html"
	TemplateModeStructured TemplateMode = "structured"
	TemplateModeRawJSON    TemplateMode = "raw_json"
)

func (m TemplateMode) Valid() bool {
	switch m {
	case TemplateModeBlocks, TemplateModeMarkdown, TemplateModeHTML, TemplateModeStructured, TemplateModeRawJSON:
		return true
	default:
		return false
	}
}

type WebhookPayloadMode string

const (
	WebhookPayloadEnvelope     WebhookPayloadMode = "envelope"
	WebhookPayloadJSONTemplate WebhookPayloadMode = "json_template"
	WebhookPayloadRawFile      WebhookPayloadMode = "raw_file"
	WebhookPayloadMultipart    WebhookPayloadMode = "multipart"
)

type WebhookAuthType string

const (
	WebhookAuthNone   WebhookAuthType = "none"
	WebhookAuthBearer WebhookAuthType = "bearer"
	WebhookAuthBasic  WebhookAuthType = "basic"
	WebhookAuthHeader WebhookAuthType = "header"
	WebhookAuthHMAC   WebhookAuthType = "hmac"
	WebhookAuthOAuth2 WebhookAuthType = "oauth2"
)

type UserRole string

const (
	RoleViewer   UserRole = "viewer"
	RoleOperator UserRole = "operator"
	RoleAdmin    UserRole = "admin"
)

func (r UserRole) Rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleAdmin:
		return 3
	default:
		return 0
	}
}

func (r UserRole) Valid() bool {
	return r.Rank() > 0
}
