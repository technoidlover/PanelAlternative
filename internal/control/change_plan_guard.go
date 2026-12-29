package control

// Optional compare-and-swap fields preserve existing billing integrations while
// allowing bulk clients to reject both account drift and catalog publication.
type changePlanInput struct {
	PlanName              string  `json:"plan_name"`
	ExpectedPlanName      *string `json:"expected_plan_name"`
	ExpectedPlanVersion   *int    `json:"expected_plan_version"`
	ExpectedQuotaRevision *int64  `json:"expected_quota_revision"`
	ExpectedTargetVersion *int    `json:"expected_target_version"`
}

func (in changePlanInput) guard(account Account, targetVersion int) (int, string, string) {
	count := 0
	for _, present := range []bool{in.ExpectedPlanName != nil, in.ExpectedPlanVersion != nil, in.ExpectedQuotaRevision != nil, in.ExpectedTargetVersion != nil} {
		if present {
			count++
		}
	}
	if count == 0 {
		return 0, "", ""
	}
	if count != 4 || !planNamePattern.MatchString(*in.ExpectedPlanName) || *in.ExpectedPlanVersion < 1 || *in.ExpectedQuotaRevision < 0 || *in.ExpectedTargetVersion < 1 {
		return 400, "invalid_guard", "all four expected account/package fields are required and must be valid"
	}
	if *in.ExpectedPlanName != account.PlanName || *in.ExpectedPlanVersion != account.PlanVersion || *in.ExpectedQuotaRevision != account.QuotaRevision || *in.ExpectedTargetVersion != targetVersion {
		return 409, "account_changed", "account quota/package or target catalog changed; refresh before submitting a new request"
	}
	return 0, "", ""
}
