package main

import (
	commandemweb "github.com/CommandemAI/commandem/web"
)

// The web app and the installed PWA show the Commandem robot, the same brand
// image as the iOS app icon. The three PNGs (192, 512 and the 180px
// apple-touch-icon) were derived ONCE from ios/Sources/Assets.xcassets/
// AppIcon.appiconset/icon-1024.png with `sips -z` and are committed under
// web/icons/ and embedded, so they ship in the binary and no icon is drawn at
// runtime. (This file used to draw a four-point star at runtime; that code is
// gone and nothing else used it.) TestWebIconsAreTheBrandRobot compares each
// served icon with the brand master.

// webIcons returns the 192, 512 and 180px (apple-touch) PNG bytes.
func webIcons() (i192, i512, iApple []byte) {
	read := func(name string) []byte {
		b, err := commandemweb.Icons.ReadFile("icons/" + name)
		if err != nil {
			return nil
		}
		return b
	}
	return read("icon-192.png"), read("icon-512.png"), read("apple-touch-icon.png")
}
