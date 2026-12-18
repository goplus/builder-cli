module github.com/goplus/builder-cli

go 1.25.0

require (
	github.com/goplus/builder/project-spec v0.0.0-20261217010220-0433ae26ef85
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
)

require golang.org/x/text v0.14.0 // indirect

replace github.com/goplus/builder/project-spec => github.com/nighca/goplus-builder/project-spec v0.0.0-20261217010220-0433ae26ef85
