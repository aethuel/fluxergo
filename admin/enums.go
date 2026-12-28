package admin

import "strconv"

// AccountFlag is one of AccountFlags.
type AccountFlag uint64

// AccountFlags are the bits of UserAdminResponse.Flags. Requests want them as text, for example AccountFlags.Partner.String().
var AccountFlags = struct {
	Staff, Partner, BugHunter, FriendlyBot, FriendlyBotManualApproval, Spammer, ProfileHidden, HighGlobalRateLimit, Deleted,
	SelfDeleted, Disabled, HasSessionStarted, RateLimitBypass, ReportBanned, VerifiedNotUnderage, AccountLimited,
	HasDismissedPremiumOnboarding, AppStoreReviewer, SuppressUnprivilegedMentions, MatureContentUnlocked, LegalHold, LimitExempt AccountFlag
}{
	Staff: 1 << 0, Partner: 1 << 2, BugHunter: 1 << 3, FriendlyBot: 1 << 4, FriendlyBotManualApproval: 1 << 5, Spammer: 1 << 6,
	ProfileHidden: 1 << 7, HighGlobalRateLimit: 1 << 33, Deleted: 1 << 34, SelfDeleted: 1 << 36, Disabled: 1 << 38,
	HasSessionStarted: 1 << 39, RateLimitBypass: 1 << 47, ReportBanned: 1 << 48, VerifiedNotUnderage: 1 << 49, AccountLimited: 1 << 50,
	HasDismissedPremiumOnboarding: 1 << 51, AppStoreReviewer: 1 << 53, SuppressUnprivilegedMentions: 1 << 54,
	MatureContentUnlocked: 1 << 60, LegalHold: 1 << 61, LimitExempt: 1 << 62,
}

func (f AccountFlag) String() string { return strconv.FormatUint(uint64(f), 10) }

// In reports whether an account has the flag: admin.AccountFlags.Staff.In(user.Flags).
func (f AccountFlag) In(flags string) bool {
	n, err := strconv.ParseUint(flags, 10, 64)
	return err == nil && n&uint64(f) != 0
}

// PremiumFlags are the bits of UserAdminResponse.PremiumFlags.
var PremiumFlags = struct {
	Discriminator, BadgeMasked, BadgeTimestampHidden, PerksSanitized, PurchaseDisabled, EnabledOverride, PerksDisabled int
}{1 << 0, 1 << 2, 1 << 3, 1 << 5, 1 << 6, 1 << 7, 1 << 8}

// DeletionReason says why an account was deleted or punished, for all fields called ReasonCode or DeletionReasonCode.
// UserRequested, Other, Inactivity, BelowMinimumAge and UnclaimedAccountAbandoned are not possible for a punishment.
var DeletionReason = struct {
	UserRequested, Other, Spam, CheatingOrExploitation, CoordinatedRaiding, AutomationOrSelfbot, NonconsensualSexualContent,
	ScamOrSocialEngineering, ChildSexualContent, PrivacyViolationOrDoxxing, HarassmentOrBullying, PaymentFraud, ChildSafetyViolation,
	BillingDisputeOrAbuse, UnsolicitedExplicitContent, GraphicViolence, BanEvasion, TokenOrCredentialScam, Inactivity,
	HateSpeechOrExtremistContent, MaliciousLinksOrMalware, ImpersonationOrFakeIdentity, ThreatsOrViolentSpeech, ViolentExtremism,
	SelfHarmPromotion, SexualContentPlacement, IllegalGoodsOrActivity, HarmfulDeception, ReportingAbuse, UnderageAccount, Copyright,
	BelowMinimumAge, UnclaimedAccountAbandoned, LegacyBillingDispute, FictionalMinorSexualContent int
}{
	1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35,
}
