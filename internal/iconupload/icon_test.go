package iconupload

import "testing"

func TestStaticSVG(t *testing.T) {
	good := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" role="img" viewBox="0 0 1024 1024"><title>Mark</title><g transform="scale(1.482)"><path d="M17 339H180V353H17Z" /></g></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="currentColor" d="M1 1L8 8Z"/></svg>`,
		`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="shade"><stop offset="0%" stop-color="#fff"/></linearGradient></defs><rect width="3" height="5" fill="url(#shade)"/></svg>`,
	}
	for _, item := range good {
		if !safeSVG([]byte(item)) {
			t.Errorf("valid static SVG was refused")
		}
	}
	for _, item := range []string{
		`<svg><foreignObject/></svg>`,
		`<svg role="other"><circle r="1"/></svg>`,
		`<svg><circle role="img" r="1"/></svg>`,
		`<svg><rect style="fill:red"/></svg>`,
		`<svg><image/></svg>`,
		`<svg><path fill="url(../image)"/></svg>`,
		`<svg><path id="unclosed"></svg>`,
		`<!-- <svg fake> --><svg><circle r="1"/></svg>`,
		`<svg/><svg/>`,
	} {
		if safeSVG([]byte(item)) {
			t.Errorf("non-static or malformed SVG was accepted")
		}
	}
}
