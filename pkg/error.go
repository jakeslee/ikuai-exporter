package pkg

type CollectError struct {
	Err  error
	Type string
}

func (e *CollectError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "failed to collect " + e.Type
}
