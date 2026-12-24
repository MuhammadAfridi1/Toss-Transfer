package main

import (
	"runtime"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const hasNativeWindow = true

// AppKit only works on the process's first thread.
func init() { runtime.LockOSThread() }

type nsRect struct{ X, Y, W, H float64 }

func sel(s string) objc.SEL     { return objc.RegisterName(s) }
func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func create(name string) objc.ID {
	return class(name).Send(sel("alloc")).Send(sel("init"))
}
func nsString(s string) objc.ID {
	return class("NSString").Send(sel("stringWithUTF8String:"), s)
}

// runNativeWindow shows the UI in a macOS window. It must be called from main
// and returns only if the system frameworks cannot be loaded.
func runNativeWindow(a *App, ui string) error {
	for _, f := range []string{"Cocoa", "WebKit"} {
		if _, err := purego.Dlopen("/System/Library/Frameworks/"+f+".framework/"+f, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return err
		}
	}
	create("NSAutoreleasePool")
	delegate, err := objc.RegisterClass("TossDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool { return true }},
		{Cmd: sel("applicationShouldTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uintptr {
			go func() { // finish files that are still arriving, then exit from main
				for a.receiving() {
					time.Sleep(300 * time.Millisecond)
				}
				a.stop()
			}()
			return 0 // NSTerminateCancel: the app ends itself
		}},
		{Cmd: sel("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:"), Fn: chooseFiles},
	})
	if err != nil {
		return err
	}
	d := objc.ID(delegate).Send(sel("alloc")).Send(sel("init"))

	app := class("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("setActivationPolicy:"), 0) // regular app with a Dock icon
	app.Send(sel("setDelegate:"), d)
	app.Send(sel("setMainMenu:"), menuBar())

	frame := nsRect{0, 0, 980, 720}
	conf := create("WKWebViewConfiguration")
	conf.Send(sel("setMediaTypesRequiringUserActionForPlayback:"), uintptr(0)) // incoming-file chime
	web := class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), frame, conf)
	web.Send(sel("setUIDelegate:"), d)
	url := class("NSURL").Send(sel("URLWithString:"), nsString(ui))
	web.Send(sel("loadRequest:"), class("NSURLRequest").Send(sel("requestWithURL:"), url))

	const titledClosableMiniaturizableResizable = uintptr(1 | 2 | 4 | 8)
	win := class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		frame, titledClosableMiniaturizableResizable, uintptr(2), false)
	win.Send(sel("setReleasedWhenClosed:"), false)
	win.Send(sel("setTitle:"), nsString("Toss Transfer"))
	win.Send(sel("setContentView:"), web)
	win.Send(sel("center"))
	win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	app.Send(sel("activateIgnoringOtherApps:"), true)
	app.Send(sel("run"))
	return nil
}

// chooseFiles answers the page's file inputs with the standard macOS dialog.
func chooseFiles(_ objc.ID, _ objc.SEL, _, params, _ objc.ID, done objc.Block) {
	p := class("NSOpenPanel").Send(sel("openPanel"))
	dirs := objc.Send[bool](params, sel("allowsDirectories"))
	p.Send(sel("setAllowsMultipleSelection:"), objc.Send[bool](params, sel("allowsMultipleSelection")))
	p.Send(sel("setCanChooseDirectories:"), dirs)
	p.Send(sel("setCanChooseFiles:"), !dirs)
	var urls objc.ID
	if objc.Send[int](p, sel("runModal")) == 1 {
		urls = p.Send(sel("URLs"))
	}
	done.Invoke(urls)
}

// menuBar provides Quit and the editing shortcuts, which macOS routes through menus.
func menuBar() objc.ID {
	bar := create("NSMenu")
	for _, m := range []struct {
		title string
		items [][3]string
	}{
		{"Toss Transfer", [][3]string{{"Hide Toss Transfer", "hide:", "h"}, {"Quit Toss Transfer", "terminate:", "q"}}},
		{"Edit", [][3]string{{"Undo", "undo:", "z"}, {"Redo", "redo:", "Z"}, {"Cut", "cut:", "x"}, {"Copy", "copy:", "c"}, {"Paste", "paste:", "v"}, {"Select All", "selectAll:", "a"}}},
		{"Window", [][3]string{{"Minimize", "performMiniaturize:", "m"}, {"Close", "performClose:", "w"}}},
	} {
		menu := class("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), nsString(m.title))
		for _, i := range m.items {
			menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsString(i[0]), sel(i[1]), nsString(i[2]))
		}
		holder := create("NSMenuItem")
		holder.Send(sel("setSubmenu:"), menu)
		bar.Send(sel("addItem:"), holder)
	}
	return bar
}
