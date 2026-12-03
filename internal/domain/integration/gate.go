package integration

type Observation struct {
	ExpectedHead        string
	ActualHead          string
	ApprovedHead        string
	ReviewApproved      bool
	IndependentCIPassed bool
	Merged              bool
	MergedCommit        string
}

// Evaluate never accepts worker assertions as approval or CI evidence.
func Evaluate(o Observation) string {
	if o.ExpectedHead == "" || o.ActualHead != o.ExpectedHead {
		return "reconciling"
	}
	authorized := o.ApprovedHead == o.ActualHead && o.ReviewApproved && o.IndependentCIPassed
	if o.Merged {
		if authorized && o.MergedCommit != "" {
			return "merged"
		}
		return "rejected"
	}
	if authorized {
		return "approved"
	}
	return "awaiting_approval"
}
