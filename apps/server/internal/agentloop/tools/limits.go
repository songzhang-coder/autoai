package tools

const (
	maxReadLines                 = 2000
	maxReadFileBytes             = 256 << 10
	maxReadImageBytes            = 2 << 20 // 与用户附图上限一致；更大的图先缩再送 vision
	readImageMaxEdge             = 1400.0
	readImageJPEGQuality         = 60
	defaultGrepHeadLimit         = 250
	defaultPersistChars          = 50000
	persistPreviewBytes          = 2000
	defaultBashTimeoutMs         = 120000
	maxBashTimeoutMs             = 600000
	postCompactMaxFiles          = 5
	postCompactTokenBudget       = 50_000
	postCompactMaxTokensPerFile  = 5_000
	postCompactMaxTokensPerSkill = 5_000
	postCompactSkillsTokenBudget = 25_000
)

// MicrocompactTrigger 对齐 TS cachedMCConfig.triggerThreshold（cache_edits 不可用时走本地 content-clear）。
const MicrocompactTrigger = 12

// MicrocompactKeepRecent 对齐 TS cachedMCConfig.keepRecent。
const MicrocompactKeepRecent = 3

// BotMicrocompactTrigger 助手本尊 soft band：更早清旧工具结果。
const BotMicrocompactTrigger = 8

// BotMicrocompactKeepRecent 助手本尊 soft band 保留最近条数。
const BotMicrocompactKeepRecent = 5

// PostCompactTokenBudget 对齐 TS POST_COMPACT_TOKEN_BUDGET。
const PostCompactTokenBudget = postCompactTokenBudget

// PostCompactMaxTokensPerFile 对齐 TS POST_COMPACT_MAX_TOKENS_PER_FILE。
const PostCompactMaxTokensPerFile = postCompactMaxTokensPerFile

// PostCompactMaxTokensPerSkill 对齐 TS POST_COMPACT_MAX_TOKENS_PER_SKILL。
const PostCompactMaxTokensPerSkill = postCompactMaxTokensPerSkill

// PostCompactSkillsTokenBudget 对齐 TS POST_COMPACT_SKILLS_TOKEN_BUDGET。
const PostCompactSkillsTokenBudget = postCompactSkillsTokenBudget

// EscalatedMaxTokens 对齐 TS ESCALATED_MAX_TOKENS。
const EscalatedMaxTokens = 64000

// MaxOutputTokenRecovery 对齐 TS MAX_OUTPUT_TOKENS_RECOVERY_LIMIT。
const MaxOutputTokenRecovery = 3

// PostCompactMaxFiles 对齐 TS POST_COMPACT_MAX_FILES_TO_RESTORE。
const PostCompactMaxFiles = postCompactMaxFiles

const (
	fileNotReadYetMsg = "File has not been read yet. Read it first before writing to it."
	// filePartiallyReadMsg 用于「只读了片段」：附上读取窗口与总行数，直接给出补读方式。
	filePartiallyReadMsg = "File was read only partially."
	fileModifiedMsg      = "File has been modified since read, either by the user or by a linter. Read it again before attempting to write it."
	// MaxTokensResumeMsg 对齐 TS max_output_tokens recovery 用户消息。
	MaxTokensResumeMsg = "Output token limit hit. Resume directly — no apology, no recap of what you were doing. Pick up mid-thought if that is where the cut happened. Break remaining work into smaller pieces."
)
