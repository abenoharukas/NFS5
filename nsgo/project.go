package main

import (
	_ "embed"
	"fmt"

	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/project"
)

//go:embed game.yaml
var gameYAML []byte

// Project is the parsed game.yaml configuration.
var Project = project.MustParse(gameYAML)

//go:embed controls.touch.yaml
var touchLayoutYAML []byte

var touchLayout = mustParseTouchLayout(touchLayoutYAML)

func mustParseTouchLayout(data []byte) input.TouchLayout {
	l, err := input.ParseTouchLayout(data)
	if err != nil {
		panic(fmt.Sprintf("nfs5: controls.touch.yaml: %v", err))
	}
	return l
}
