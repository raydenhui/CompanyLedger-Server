package domain

// FCSettings holds mutable per-FC display and loan settings.
type FCSettings struct {
	FCName              string `json:"fc_name"`
	World               string `json:"world"`
	DefaultLoanDailyBps int64  `json:"default_loan_daily_bps"`
	PublicReadOnly      bool   `json:"public_readonly"`
}

// User represents an authenticated Web UI account bound to an optional in-game character.
type User struct {
	ID             int64  `json:"id"`
	Username       string `json:"username"`
	PasswordHash   string `json:"-"`
	CharacterName  string `json:"character_name"`
	Role           string `json:"role"`
	IsActive       bool   `json:"is_active"`
	SessionVersion int    `json:"-"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	LastLoginAt    string `json:"last_login_at,omitempty"`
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
	NoInterestDays int    `json:"no_interest_days"`
	Details        string `json:"details"`
	Source         string `json:"source"`
	CreatedBy      string `json:"created_by"`
	CreatedAt      string `json:"created_at"`
	DedupeKey      string `json:"-"`
}

// TransactionCreateRequest represents incoming transaction payloads.
type TransactionCreateRequest struct {
	Kind           string `json:"kind"`
	Scope          string `json:"scope,omitempty"`
	Category       string `json:"category,omitempty"`
	MemberName     string `json:"member_name,omitempty"`
	AmountGil      int64  `json:"amount_gil"`
	TxDate         string `json:"tx_date,omitempty"`
	NoInterestDays int    `json:"no_interest_days,omitempty"`
	Details        string `json:"details,omitempty"`
	Source         string `json:"source,omitempty"`
	DeltaID        *int64 `json:"delta_id,omitempty"`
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
	FCName                string                 `json:"fc_name"`
	World                 string                 `json:"world"`
	TotalRecords          int                    `json:"total_records"`
	LastTransactionDate   string                 `json:"last_transaction_date"`
	TotalAssetsGil        int64                  `json:"total_assets_gil"`
	ChestBalanceGil       int64                  `json:"chest_balance_gil"`
	MemberDepositsGil     int64                  `json:"member_deposits_gil"`
	ContributingMembers   int                    `json:"contributing_members"`
	OutstandingLoansGil   int64                  `json:"outstanding_loans_gil"`
	ActiveLoanCount       int                    `json:"active_loan_count"`
	OperatingIncomeGil    int64                  `json:"operating_income_gil"`
	OperatingExpenseGil   int64                  `json:"operating_expense_gil"`
	NetOperatingGil       int64                  `json:"net_operating_gil"`
	PassThroughIncomeGil  int64                  `json:"pass_through_income_gil"`
	PassThroughExpenseGil int64                  `json:"pass_through_expense_gil"`
	HousingExpenseGil     int64                  `json:"housing_expense_gil"`
	SubCapexGil           int64                  `json:"sub_capex_gil"`
	SubRevenueGil         int64                  `json:"sub_revenue_gil"`
	SubNetGil             int64                  `json:"sub_net_gil"`
	HousingSubNetGil      int64                  `json:"housing_sub_net_gil"`
	ReconciliationOK      bool                   `json:"reconciliation_ok"`
	LatestAudit           *ChestAudit            `json:"latest_audit"`
	ExpenseBreakdown      []ExpenseBreakdownItem `json:"expense_breakdown"`
	BalanceHistory        []BalancePoint         `json:"balance_history"`
}

// MemberFinancialSummary mirrors per-member contribution and loan totals.
type MemberFinancialSummary struct {
	ID            int64   `json:"id,omitempty"`
	Name          string  `json:"name"`
	Role          string  `json:"role,omitempty"`
	DiscordUserID string  `json:"discord_user_id,omitempty"`
	TotalDeposit  int64   `json:"total_deposit_gil"`
	SharePercent  float64 `json:"share_percent"`
	DepositCount  int     `json:"deposit_count"`
	LastDeposit   string  `json:"last_deposit"`
	Borrowed      int64   `json:"borrowed_gil"`
	Repaid        int64   `json:"repaid_gil"`
	Arrears       int64   `json:"arrears_gil"`
	Status        string  `json:"status"`
}

// ActiveLoanSummary describes an unpaid member loan with overdue interest.
type ActiveLoanSummary struct {
	Member       string `json:"member"`
	PrincipalGil int64  `json:"principal_gil"`
	IssuedDate   string `json:"issued_date"`
	DueDate      string `json:"due_date"`
	OverdueDays  int    `json:"overdue_days"`
	DailyBps     int64  `json:"daily_bps"`
	TotalOwedGil int64  `json:"total_owed_gil"`
}

// MembersResponse carries roster totals, per-member stats, and active loans.
type MembersResponse struct {
	Total       MemberFinancialSummary   `json:"total"`
	Members     []MemberFinancialSummary `json:"members"`
	ActiveLoans []ActiveLoanSummary      `json:"active_loans"`
}

// APIKeyRecord stores scoped Bearer credentials (never exposes key hash).
type APIKeyRecord struct {
	ID         int64  `json:"id"`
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
