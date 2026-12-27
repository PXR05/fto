package config

var BuildChannel = "dev"

func IsDev() bool {
	return BuildChannel != "release"
}

func AppName() string {
	if IsDev() {
		return "fto-dev"
	}
	return "fto"
}
