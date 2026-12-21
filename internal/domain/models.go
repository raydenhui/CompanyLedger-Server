package domain

// ModuleFlags toggles optional Web UI sections and accounting features per Free Company.
type ModuleFlags struct {
	MemberBanking      bool `json:"member_banking"`
	Withdrawals        bool `json:"withdrawals"`
	MemberShares       bool `json:"member_shares"`
	Submarines         bool `json:"submarines"`
	Submissions        bool `json:"submissions"`
	Watchlist          bool `json:"watchlist"`
	ChestAudits        bool `json:"chest_audits"`
	BalanceChart       bool `json:"balance_chart"`
	ExpenseChart       bool `json:"expense_chart"`
	WorkshopROI        bool `json:"workshop_roi"`
	MemberDirectSubmit bool `json:"member_direct_submit"`
}

// FCSettings holds mutable per-FC display, preset, privacy, telemetry, and module settings.
type FCSettings struct {
	ID                        int64  `json:"id"`
	Slug                      string `json:"slug"`
	FCGameID                  string `json:"fc_game_id"`
	FCName                    string `json:"fc_name"`
	World                     string `json:"world"`
	Preset                    string `json:"preset"`
	PublicReadOnly            bool   `json:"public_readonly"`
	PrivacyMode               string `json:"privacy_mode"`
	SavingsGoalName           string `json:"savings_goal_name"`
	SavingsGoalGil            int64  `json:"savings_goal_gil"`
	EnableMemberBanking       bool   `json:"enable_member_banking"`
	EnableWithdrawals         bool   `json:"enable_withdrawals"`
	EnableMemberShares        bool   `json:"enable_member_shares"`
	EnableSubmarines          bool   `json:"enable_submarines"`
	EnableSubmissions         bool   `json:"enable_submissions"`
	EnableWatchlist           bool   `json:"enable_watchlist"`
	EnableChestAudits         bool   `json:"enable_chest_audits"`
	EnableBalanceChart        bool   `json:"enable_balance_chart"`
	EnableExpenseChart        bool   `json:"enable_expense_chart"`
	ShowWorkshopROI           bool   `json:"show_workshop_roi"`
	MemberDirectSubmit        bool   `json:"member_direct_submit"`
	RequireWithdrawalApproval bool   `json:"require_withdrawal_approval"`
	AutoLogVoyageIncome       bool   `json:"auto_log_voyage_income"`
	DeltaAutoAuditMode        string `json:"delta_auto_audit_mode"`
	LowMRMThreshold           int    `json:"low_mrm_threshold"`
	LowCeruleumThreshold      int    `json:"low_ceruleum_threshold"`
	CreatedAt                 string `json:"created_at,omitempty"`
}

// SettingsUpdateRequest uses pointer fields so partial callers never clobber unset options.
type SettingsUpdateRequest struct {
	FCGameID                  *string `json:"fc_game_id,omitempty"`
	FCName                    *string `json:"fc_name,omitempty"`
	World                     *string `json:"world,omitempty"`
	Preset                    *string `json:"preset,omitempty"`
	ApplyPreset               *bool   `json:"apply_preset,omitempty"`
	PublicReadOnly            *bool   `json:"public_readonly,omitempty"`
	PrivacyMode               *string `json:"privacy_mode,omitempty"`
	SavingsGoalName           *string `json:"savings_goal_name,omitempty"`
	SavingsGoalGil            *int64  `json:"savings_goal_gil,omitempty"`
	EnableMemberBanking       *bool   `json:"enable_member_banking,omitempty"`
	EnableWithdrawals         *bool   `json:"enable_withdrawals,omitempty"`
	EnableMemberShares        *bool   `json:"enable_member_shares,omitempty"`
	EnableSubmarines          *bool   `json:"enable_submarines,omitempty"`
	EnableSubmissions         *bool   `json:"enable_submissions,omitempty"`
	EnableWatchlist           *bool   `json:"enable_watchlist,omitempty"`
	EnableChestAudits         *bool   `json:"enable_chest_audits,omitempty"`
	EnableBalanceChart        *bool   `json:"enable_balance_chart,omitempty"`
	EnableExpenseChart        *bool   `json:"enable_expense_chart,omitempty"`
	ShowWorkshopROI           *bool   `json:"show_workshop_roi,omitempty"`
	MemberDirectSubmit        *bool   `json:"member_direct_submit,omitempty"`
	RequireWithdrawalApproval *bool   `json:"require_withdrawal_approval,omitempty"`
	AutoLogVoyageIncome       *bool   `json:"auto_log_voyage_income,omitempty"`
	DeltaAutoAuditMode        *string `json:"delta_auto_audit_mode,omitempty"`
	LowMRMThreshold           *int    `json:"low_mrm_threshold,omitempty"`
	LowCeruleumThreshold      *int    `json:"low_ceruleum_threshold,omitempty"`
}

// FCWorkspaceSummary describes a Free Company workspace in multi-FC selectors.
type FCWorkspaceSummary struct {
	ID             int64  `json:"id"`
	Slug           string `json:"slug"`
	FCGameID       string `json:"fc_game_id,omitempty"`
	FCName         string `json:"fc_name"`
	World          string `json:"world"`
	Preset         string `json:"preset"`
	PublicReadOnly bool   `json:"public_readonly"`
	PrivacyMode    string `json:"privacy_mode"`
}

// FCCategory is a configurable income or expense category belonging to one FC.
type FCCategory struct {
	ID               int64  `json:"id"`
	FCID             int64  `json:"fc_id"`
	Kind             string `json:"kind"`
	Name             string `json:"name"`
	IsWorkshopMetric bool   `json:"is_workshop_metric"`
	Color            string `json:"color,omitempty"`
	SortOrder        int    `json:"sort_order"`
	IsArchived       bool   `json:"is_archived"`
}

// BudgetFund represents a configurable goal or fund card shown on the FC Overview.
type BudgetFund struct {
	ID              int64   `json:"id"`
	FCID            int64   `json:"fc_id"`
	Name            string  `json:"name"`
	TargetGil       int64   `json:"target_gil"`
	CategoryFilter  string  `json:"category_filter"`
	Mode            string  `json:"mode"`
	SortOrder       int     `json:"sort_order"`
	CurrentGil      int64   `json:"current_gil"`
	ProgressPercent float64 `json:"progress_percent"`
}

// User represents an authenticated Web UI account bound to an optional in-game character.
type User struct {
	ID              int64  `json:"id"`
	Username        string `json:"username"`
	PasswordHash    string `json:"-"`
	CharacterName   string `json:"character_name"`
	DiscordUserID   string `json:"discord_user_id,omitempty"`
	DiscordUsername string `json:"discord_username,omitempty"`
	Role            string `json:"role"`
	IsActive        bool   `json:"is_active"`
	SessionVersion  int    `json:"-"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	LastLoginAt     string `json:"last_login_at,omitempty"`
}

// DiscordLinkCodeResponse returns a generated one-time code to claim inside Discord.
type DiscordLinkCodeResponse struct {
	Code             string `json:"code"`
	ExpiresAt        string `json:"expires_at"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
	Command          string `json:"command"`
}

// DiscordProfileResponse describes a server profile bound to a Discord account.
type DiscordProfileResponse struct {
	Bound           bool                  `json:"bound"`
	Subject         string                `json:"subject"`
	UserID          int64                 `json:"user_id,omitempty"`
	Username        string                `json:"username"`
	CharacterName   string                `json:"character_name"`
	Role            string                `json:"role"`
	IsActive        bool                  `json:"is_active"`
	DiscordUserID   string                `json:"discord_user_id,omitempty"`
	DiscordUsername string                `json:"discord_username,omitempty"`
	Summary         *CharacterSelfSummary `json:"summary,omitempty"`
}

// Member represents a Free Company member in the ledger roster.
type Member struct {
	ID            int64  `json:"id"`
	CharacterName string `json:"character_name"`
	DiscordUserID string `json:"discord_user_id,omitempty"`
	Role          string `json:"role"`
	IsActive      bool   `json:"is_active"`
	CreatedAt     string `json:"created_at"`
}

// Transaction is a persisted financial entry.
type Transaction struct {
	ID             int64  `json:"id"`
	TxDate         string `json:"tx_date"`
	Kind           string `json:"kind"`
	Category       string `json:"category"`
	Scope          string `json:"scope"`
	MemberName     string `json:"member_name"`
	AmountGil      int64  `json:"amount_gil"`
	ChestFlowGil   int64  `json:"chest_flow_gil"`
	AssetImpactGil int64  `json:"asset_impact_gil"`
	ChestBalance   int64  `json:"chest_balance_gil"`
	Details        string `json:"details"`
	Source         string `json:"source"`
	CreatedBy      string `json:"created_by"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at,omitempty"`
	UpdatedBy      string `json:"updated_by,omitempty"`
	DedupeKey      string `json:"-"`
}

// TransactionCreateRequest represents incoming transaction payloads.
type TransactionCreateRequest struct {
	Kind       string `json:"kind"`
	Scope      string `json:"scope,omitempty"`
	Category   string `json:"category,omitempty"`
	MemberName string `json:"member_name,omitempty"`
	AmountGil  int64  `json:"amount_gil"`
	TxDate     string `json:"tx_date,omitempty"`
	Details    string `json:"details,omitempty"`
	Source     string `json:"source,omitempty"`
	CreatedBy  string `json:"created_by,omitempty"`
	DeltaID    *int64 `json:"delta_id,omitempty"`
}

// ChestAudit is an append-only chest reconciliation record.
type ChestAudit struct {
	ID          int64  `json:"id"`
	AuditedAt   string `json:"audited_at"`
	AuditDate   string `json:"audit_date"`
	AuditedBy   string `json:"audited_by"`
	ActualGil   int64  `json:"actual_gil"`
	ExpectedGil int64  `json:"expected_gil"`
	VarianceGil int64  `json:"variance_gil"`
	Status      string `json:"status"`
	Notes       string `json:"notes"`
	Source      string `json:"source"`
}

// ChestAuditCreateRequest represents a new Chest audit check.
type ChestAuditCreateRequest struct {
	ActualGil int64  `json:"actual_gil"`
	AuditedBy string `json:"audited_by,omitempty"`
	AuditDate string `json:"audit_date,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Source    string `json:"source,omitempty"`
}

// GilDelta is an observed in-game Company Chest Gil change.
type GilDelta struct {
	ID                  int64  `json:"id"`
	ObservedAt          string `json:"observed_at"`
	PreviousGil         int64  `json:"previous_gil"`
	NewGil              int64  `json:"new_gil"`
	DeltaGil            int64  `json:"delta_gil"`
	ObservedBy          string `json:"observed_by"`
	Note                string `json:"note,omitempty"`
	LinkedTransactionID *int64 `json:"linked_transaction_id,omitempty"`
}

// GilDeltaCreateRequest records a delta reported by the plugin.
type GilDeltaCreateRequest struct {
	ObservedAt  string `json:"observed_at,omitempty"`
	PreviousGil int64  `json:"previous_gil"`
	NewGil      int64  `json:"new_gil"`
	DeltaGil    int64  `json:"delta_gil"`
	ObservedBy  string `json:"observed_by,omitempty"`
	Note        string `json:"note,omitempty"`
}

// VoyageLootItem describes one loot stack returned by a submersible.
type VoyageLootItem struct {
	ItemID          uint32 `json:"item_id"`
	Name            string `json:"name"`
	Quantity        int    `json:"quantity"`
	VendorPriceEach uint32 `json:"vendor_price_each"`
	IsHQ            bool   `json:"is_hq"`
}

// SubmarineSlot holds current status for one workshop slot (1..4).
type SubmarineSlot struct {
	SlotIndex              int              `json:"slot_index"`
	Name                   string           `json:"name"`
	Rank                   int              `json:"rank"`
	BuildCode              string           `json:"build_code"`
	RouteCode              string           `json:"route_code"`
	ReturnTimeUnix         int64            `json:"return_time_unix"`
	CurrentExp             uint64           `json:"current_exp"`
	NextLevelExp           uint64           `json:"next_level_exp"`
	SalvagedAccessoriesGil int64            `json:"salvaged_accessories_gil"`
	TotalVendorGil         int64            `json:"total_vendor_gil"`
	EstGilPerCycle         int64            `json:"est_gil_per_cycle"`
	Notes                  string           `json:"notes"`
	UpdatedAt              string           `json:"updated_at"`
	LastLoot               []VoyageLootItem `json:"last_loot,omitempty"`
}

// StockSnapshot captures workshop consumables stock at a point in time.
type StockSnapshot struct {
	ID               int64  `json:"id,omitempty"`
	CapturedAt       string `json:"captured_at"`
	CapturedBy       string `json:"captured_by"`
	ChestMRM         int    `json:"chest_mrm"`
	BagMRM           int    `json:"bag_mrm"`
	TotalMRM         int    `json:"total_mrm"`
	FullRepairsLeft  int    `json:"full_repairs_left"`
	ChestCeruleum    int    `json:"chest_ceruleum"`
	BagCeruleum      int    `json:"bag_ceruleum"`
	TotalCeruleum    int    `json:"total_ceruleum"`
	FCCredits        int    `json:"fc_credits"`
	RestockStatus    string `json:"restock_status"`
}

// SubmarineSyncRequest is sent by CompanyLedger when syncing Workshop data.
type SubmarineSyncRequest struct {
	CapturedAt string          `json:"captured_at,omitempty"`
	CapturedBy string          `json:"captured_by,omitempty"`
	Fleet      []SubmarineSlot `json:"fleet"`
	Stock      *StockSnapshot  `json:"stock,omitempty"`
}

// VoyageRecord stores one completed historical submersible voyage and its loot.
type VoyageRecord struct {
	ID                     int64            `json:"id"`
	SlotIndex              int              `json:"slot_index"`
	SubmarineName          string           `json:"submarine_name"`
	CompletedAt            string           `json:"completed_at"`
	ReturnTimeUnix         int64            `json:"return_time_unix"`
	RouteCode              string           `json:"route_code"`
	SalvagedAccessoriesGil int64            `json:"salvaged_accessories_gil"`
	TotalVendorGil         int64            `json:"total_vendor_gil"`
	Loot                   []VoyageLootItem `json:"loot,omitempty"`
}

// SubmarineROI summarizes submersible financial performance from ledger entries.
type SubmarineROI struct {
	CapexGil       int64   `json:"capex_gil"`
	RevenueGil     int64   `json:"revenue_gil"`
	NetProfitGil   int64   `json:"net_profit_gil"`
	ROIPercent     float64 `json:"roi_percent"`
	ExpenseEntries int     `json:"expense_entries"`
	IncomeEntries  int     `json:"income_entries"`
}

// SubmarinesResponse combines ROI, fleet slots, latest stock, and recent voyages.
type SubmarinesResponse struct {
	ServerTime     string          `json:"server_time"`
	ServerTimeUnix int64           `json:"server_time_unix"`
	ROI            SubmarineROI    `json:"roi"`
	Fleet          []SubmarineSlot `json:"fleet"`
	Stock          *StockSnapshot  `json:"stock"`
	RecentVoyages  []VoyageRecord  `json:"recent_voyages"`
}

// ExpenseBreakdownItem aggregates operating expenses by category.
type ExpenseBreakdownItem struct {
	Category  string  `json:"category"`
	AmountGil int64   `json:"amount_gil"`
	Percent   float64 `json:"percent"`
	Entries   int     `json:"entries"`
}

// BalancePoint marks the chest balance on a given date for trend charting.
type BalancePoint struct {
	Date            string `json:"date"`
	ChestBalanceGil int64  `json:"chest_balance_gil"`
}

// OverviewResponse holds computed treasury KPIs and chart series.
type OverviewResponse struct {
	FCID                    int64                  `json:"fc_id"`
	Slug                    string                 `json:"slug"`
	FCName                  string                 `json:"fc_name"`
	World                   string                 `json:"world"`
	Preset                  string                 `json:"preset"`
	PrivacyMode             string                 `json:"privacy_mode"`
	Redacted                bool                   `json:"redacted,omitempty"`
	AutoLogVoyageIncome     bool                   `json:"auto_log_voyage_income"`
	DeltaAutoAuditMode      string                 `json:"delta_auto_audit_mode"`
	TotalRecords            int                    `json:"total_records"`
	LastTransactionDate     string                 `json:"last_transaction_date"`
	TotalAssetsGil          int64                  `json:"total_assets_gil"`
	ChestBalanceGil         int64                  `json:"chest_balance_gil"`
	MemberDepositsGil       int64                  `json:"member_deposits_gil"`
	ContributingMembers     int                    `json:"contributing_members"`
	MemberWithdrawalsGil    int64                  `json:"member_withdrawals_gil"`
	OperatingIncomeGil      int64                  `json:"operating_income_gil"`
	OperatingExpenseGil     int64                  `json:"operating_expense_gil"`
	NetOperatingGil         int64                  `json:"net_operating_gil"`
	PassThroughIncomeGil    int64                  `json:"pass_through_income_gil"`
	PassThroughExpenseGil   int64                  `json:"pass_through_expense_gil"`
	HousingExpenseGil       int64                  `json:"housing_expense_gil"`
	SubCapexGil             int64                  `json:"sub_capex_gil"`
	SubRevenueGil           int64                  `json:"sub_revenue_gil"`
	SubNetGil               int64                  `json:"sub_net_gil"`
	HousingSubNetGil        int64                  `json:"housing_sub_net_gil"`
	ReconciliationOK        bool                   `json:"reconciliation_ok"`
	SavingsGoalName         string                 `json:"savings_goal_name,omitempty"`
	SavingsGoalGil          int64                  `json:"savings_goal_gil"`
	PendingSubmissionsCount int                    `json:"pending_submissions_count"`
	Modules                 ModuleFlags            `json:"modules"`
	BudgetFunds             []BudgetFund           `json:"budget_funds"`
	LatestAudit             *ChestAudit            `json:"latest_audit"`
	ExpenseBreakdown        []ExpenseBreakdownItem `json:"expense_breakdown"`
	BalanceHistory          []BalancePoint         `json:"balance_history"`
}

// MemberFinancialSummary mirrors per-member contribution and withdrawal totals.
type MemberFinancialSummary struct {
	ID              int64   `json:"id,omitempty"`
	Name            string  `json:"name"`
	Role            string  `json:"role,omitempty"`
	DiscordUserID   string  `json:"discord_user_id,omitempty"`
	IsActive        bool    `json:"is_active"`
	TotalDeposit    int64   `json:"total_deposit_gil"`
	GrossDeposit    int64   `json:"gross_deposit_gil"`
	TotalWithdrawn  int64   `json:"total_withdrawn_gil"`
	SharePercent    float64 `json:"share_percent"`
	DepositCount    int     `json:"deposit_count"`
	WithdrawalCount int     `json:"withdrawal_count"`
	LastDeposit     string  `json:"last_deposit"`
}

// MembersResponse carries roster totals and per-member stats.
type MembersResponse struct {
	Total   MemberFinancialSummary   `json:"total"`
	Members []MemberFinancialSummary `json:"members"`
}

// APIKeyRecord stores scoped Bearer credentials (never exposes key hash).
// FCID of 0 indicates a multi-FC key allowed to target any FC via headers/query.
type APIKeyRecord struct {
	ID         int64  `json:"id"`
	FCID       int64  `json:"fc_id"`
	Label      string `json:"label"`
	Scope      string `json:"scope"`
	KeyPrefix  string `json:"key_prefix"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	CreatedAt  string `json:"created_at"`
	RevokedAt  string `json:"revoked_at,omitempty"`
}

// WebhookEndpoint configures outbound Discord embed alerts.
type WebhookEndpoint struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	MaskedURL         string `json:"masked_url"`
	URL               string `json:"-"`
	NotifyOnAudit     bool   `json:"notify_on_audit"`
	NotifyOnTx        bool   `json:"notify_on_tx"`
	NotifyOnDelta     bool   `json:"notify_on_delta"`
	MinDeltaGil       int64  `json:"min_delta_gil"`
	NotifyOnSubReturn bool   `json:"notify_on_sub_return"`
	CreatedAt         string `json:"created_at"`
}

// PendingSubmission represents a player-submitted transaction waiting for officer approval.
type PendingSubmission struct {
	ID                    int64  `json:"id"`
	SubmittedByUserID     int64  `json:"submitted_by_user_id"`
	SubmittedByName       string `json:"submitted_by_name"`
	TxDate                string `json:"tx_date"`
	Kind                  string `json:"kind"`
	Category              string `json:"category"`
	Scope                 string `json:"scope"`
	MemberName            string `json:"member_name"`
	AmountGil             int64  `json:"amount_gil"`
	Details               string `json:"details"`
	Status                string `json:"status"`
	ReviewedBy            string `json:"reviewed_by,omitempty"`
	ReviewedAt            string `json:"reviewed_at,omitempty"`
	ReviewNote            string `json:"review_note,omitempty"`
	ApprovedTransactionID *int64 `json:"approved_transaction_id,omitempty"`
	CreatedAt             string `json:"created_at"`
}

// ChestResource represents a tracked shared Free Company Chest item or reserve.
type ChestResource struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Quantity       int    `json:"quantity"`
	TargetQuantity int    `json:"target_quantity"`
	Unit           string `json:"unit"`
	ChestTab       string `json:"chest_tab"`
	Notes          string `json:"notes"`
	UpdatedBy      string `json:"updated_by"`
	UpdatedAt      string `json:"updated_at"`
}

// CharacterSelfSummary holds the signed-in user's bound character ledger summary.
type CharacterSelfSummary struct {
	CharacterName      string                  `json:"character_name"`
	Member             *MemberFinancialSummary `json:"member,omitempty"`
	RecentTransactions []Transaction           `json:"recent_transactions"`
	PendingSubmissions int                     `json:"pending_submissions"`
}

// SubmarineUpsertRequest updates or dispatches a submarine slot manually from Web UI / Discord.
type SubmarineUpsertRequest struct {
	Name            string `json:"name"`
	Rank            int    `json:"rank"`
	BuildCode       string `json:"build_code"`
	RouteCode       string `json:"route_code"`
	ReturnTimeUnix  int64  `json:"return_time_unix"`
	DurationMinutes int    `json:"duration_minutes"`
	EstGilPerCycle  int64  `json:"est_gil_per_cycle"`
	Notes           string `json:"notes"`
}

// ManualVoyageRequest records a completed submersible voyage (and optional income entry) without a plugin.
type ManualVoyageRequest struct {
	RouteCode              string `json:"route_code"`
	SalvagedAccessoriesGil int64  `json:"salvaged_accessories_gil"`
	TotalVendorGil         int64  `json:"total_vendor_gil"`
	LootSummary            string `json:"loot_summary"`
	LogIncome              bool   `json:"log_income"`
	NextDurationMinutes    int    `json:"next_duration_minutes"`
}

// ManualStockRequest records workshop consumables (absolute values or deltas) with optional expense entry.
type ManualStockRequest struct {
	ChestMRM       *int   `json:"chest_mrm,omitempty"`
	BagMRM         *int   `json:"bag_mrm,omitempty"`
	ChestCeruleum  *int   `json:"chest_ceruleum,omitempty"`
	BagCeruleum    *int   `json:"bag_ceruleum,omitempty"`
	FCCredits      *int   `json:"fc_credits,omitempty"`
	DeltaMRM       int    `json:"delta_mrm,omitempty"`
	DeltaCeruleum  int    `json:"delta_ceruleum,omitempty"`
	DeltaFCCredits int    `json:"delta_fc_credits,omitempty"`
	ExpenseGil     int64  `json:"expense_gil,omitempty"`
	ExpenseDetails string `json:"expense_details,omitempty"`
	CapturedBy     string `json:"captured_by,omitempty"`
}

// LocalBackupImportRequest imports standalone CompanyLedger LocalLedgerData JSON exports.
type LocalBackupImportRequest struct {
	Transactions []struct {
		TxDate         string `json:"TxDate"`
		Kind           any    `json:"Kind"`
		Scope          string `json:"Scope"`
		Category       string `json:"Category"`
		MemberName   string `json:"MemberName"`
		AmountGil    int64  `json:"AmountGil"`
		Details      string `json:"Details"`
		CreatedAtUtc string `json:"CreatedAtUtc"`
	} `json:"Transactions"`
	Audits []struct {
		AuditedAtUtc string `json:"AuditedAtUtc"`
		AuditDate    string `json:"AuditDate"`
		AuditedBy    string `json:"AuditedBy"`
		ActualGil    int64  `json:"ActualGil"`
		Notes        string `json:"Notes"`
	} `json:"Audits"`
	Voyages []struct {
		SlotIndex              int              `json:"SlotIndex"`
		SubmarineName          string           `json:"SubmarineName"`
		CompletedAtUtc         string           `json:"CompletedAtUtc"`
		ReturnTimeUnix         int64            `json:"ReturnTimeUnix"`
		RouteCode              string           `json:"RouteCode"`
		SalvagedAccessoriesGil int64            `json:"SalvagedAccessoriesGil"`
		TotalVendorGil         int64            `json:"TotalVendorGil"`
		DedupeKey              string           `json:"DedupeKey"`
		Loot                   []VoyageLootItem `json:"Loot"`
	} `json:"Voyages"`
	StockHistory []struct {
		CapturedAtUtc string `json:"CapturedAtUtc"`
		ChestMrm      int    `json:"ChestMrm"`
		BagMrm        int    `json:"BagMrm"`
		ChestCeruleum int    `json:"ChestCeruleum"`
		BagCeruleum   int    `json:"BagCeruleum"`
	} `json:"StockHistory"`
}
