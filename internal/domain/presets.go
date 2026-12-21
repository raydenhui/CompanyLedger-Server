package domain

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	PresetSimpleTreasury = "simple_treasury"
	PresetWorkshopFocus  = "workshop_focus"
	PresetCoopBank       = "coop_bank"
	PresetCustom         = "custom"

	PrivacyOpen           = "open"
	PrivacyPrivateMembers = "private_members"
	PrivacyOfficersOnly   = "officers_only"

	DeltaModeRecordOnly = "record_only"
	DeltaModeAutoAudit  = "auto_audit"

	FundModeChestBalance    = "chest_balance"
	FundModeDonations       = "donations"
	FundModeCategoryNet     = "category_net"
	FundModeCategoryExpense = "category_expense"
)

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

// ValidPreset reports whether preset is a recognized management preset.
func ValidPreset(preset string) bool {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case PresetSimpleTreasury, PresetWorkshopFocus, PresetCoopBank, PresetCustom:
		return true
	default:
		return false
	}
}

// ValidPrivacyMode reports whether mode is a recognized FC privacy policy.
func ValidPrivacyMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case PrivacyOpen, PrivacyPrivateMembers, PrivacyOfficersOnly:
		return true
	default:
		return false
	}
}

// ValidDeltaAutoAuditMode reports whether mode is supported for plugin Gil delta events.
func ValidDeltaAutoAuditMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case DeltaModeRecordOnly, DeltaModeAutoAudit:
		return true
	default:
		return false
	}
}

// ValidBudgetFundMode reports whether mode is a recognized budget fund calculation method.
func ValidBudgetFundMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case FundModeChestBalance, FundModeDonations, FundModeCategoryNet, FundModeCategoryExpense:
		return true
	default:
		return false
	}
}

// ApplyPreset updates settings flags to match a named FC management style.
func ApplyPreset(settings *FCSettings, preset string) error {
	p := strings.ToLower(strings.TrimSpace(preset))
	if p == "" {
		p = PresetSimpleTreasury
	}
	switch p {
	case PresetSimpleTreasury:
		settings.Preset = PresetSimpleTreasury
		settings.EnableMemberBanking = false
		settings.EnableWithdrawals = false
		settings.EnableMemberShares = false
		settings.EnableSubmarines = true
		settings.EnableSubmissions = true
		settings.EnableWatchlist = true
		settings.EnableChestAudits = true
		settings.EnableBalanceChart = true
		settings.EnableExpenseChart = true
		settings.ShowWorkshopROI = false
		settings.MemberDirectSubmit = true
		settings.AutoLogVoyageIncome = false
		settings.DeltaAutoAuditMode = DeltaModeRecordOnly
		return nil

	case PresetWorkshopFocus:
		settings.Preset = PresetWorkshopFocus
		settings.EnableMemberBanking = false
		settings.EnableWithdrawals = false
		settings.EnableMemberShares = false
		settings.EnableSubmarines = true
		settings.EnableSubmissions = false
		settings.EnableWatchlist = true
		settings.EnableChestAudits = true
		settings.EnableBalanceChart = true
		settings.EnableExpenseChart = false
		settings.ShowWorkshopROI = true
		settings.MemberDirectSubmit = false
		settings.AutoLogVoyageIncome = true
		settings.DeltaAutoAuditMode = DeltaModeRecordOnly
		return nil

	case PresetCoopBank:
		settings.Preset = PresetCoopBank
		settings.EnableMemberBanking = true
		settings.EnableWithdrawals = true
		settings.EnableMemberShares = true
		settings.EnableSubmarines = true
		settings.EnableSubmissions = true
		settings.EnableWatchlist = true
		settings.EnableChestAudits = true
		settings.EnableBalanceChart = true
		settings.EnableExpenseChart = true
		settings.ShowWorkshopROI = true
		settings.MemberDirectSubmit = true
		settings.AutoLogVoyageIncome = false
		settings.DeltaAutoAuditMode = DeltaModeRecordOnly
		return nil

	case PresetCustom:
		settings.Preset = PresetCustom
		return nil

	default:
		return fmt.Errorf("unknown management preset %q", preset)
	}
}

// DefaultCategoriesForNewFC returns neutral FFXIV income and expense categories seeded for new FCs.
func DefaultCategoriesForNewFC() []FCCategory {
	return []FCCategory{
		{Kind: "income", Name: "Submarines / Workshop", IsWorkshopMetric: true, SortOrder: 10},
		{Kind: "income", Name: "Donations", SortOrder: 20},
		{Kind: "income", Name: "Market Board / Crafting", SortOrder: 30},
		{Kind: "income", Name: "Events & Giveaways", SortOrder: 40},
		{Kind: "income", Name: "Others", SortOrder: 90},
		{Kind: "expense", Name: "Submarines / Workshop", IsWorkshopMetric: true, SortOrder: 10},
		{Kind: "expense", Name: "Housing", SortOrder: 20},
		{Kind: "expense", Name: "FC Buffs & Consumables", SortOrder: 30},
		{Kind: "expense", Name: "Events & Giveaways", SortOrder: 40},
		{Kind: "expense", Name: "Others", SortOrder: 90},
	}
}

// SlugifyFC converts a Free Company display name into a short lowercase ASCII slug.
func SlugifyFC(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		return "fc"
	}
	return s
}

// ModuleFlagsFromSettings constructs the Web UI/API module toggle summary from FCSettings.
func ModuleFlagsFromSettings(s FCSettings) ModuleFlags {
	return ModuleFlags{
		MemberBanking:      s.EnableMemberBanking,
		Withdrawals:        s.EnableWithdrawals && s.EnableMemberBanking,
		MemberShares:       s.EnableMemberShares && s.EnableMemberBanking,
		Submarines:         s.EnableSubmarines,
		Submissions:        s.EnableSubmissions,
		Watchlist:          s.EnableWatchlist,
		ChestAudits:        s.EnableChestAudits,
		BalanceChart:       s.EnableBalanceChart,
		ExpenseChart:       s.EnableExpenseChart,
		WorkshopROI:        s.ShowWorkshopROI,
		MemberDirectSubmit: s.MemberDirectSubmit,
	}
}
