package app

func friendlyErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
