package policy

// Principal is created by the authenticated API boundary, never by model input.
// This release has one installation-scoped operator identity.
type Principal struct {
	Actor     string
	Read      bool
	Configure bool
}

func Operator() Principal { return Principal{Actor: "operator", Read: true, Configure: true} }
