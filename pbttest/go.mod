// Property-based tests of ng, in a module of their own so that ng itself
// keeps no dependencies: pbt is needed here only.
module github.com/Shougo/ng/pbttest

go 1.25

require (
	github.com/Shougo/ng v0.0.0
	go.ymotongpoo.com/pbt v0.8.3
)

replace github.com/Shougo/ng => ../
