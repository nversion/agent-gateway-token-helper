//go:build darwin && cgo

package tray

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -lobjc
#include <stdlib.h>
#include <dlfcn.h>
#include <objc/runtime.h>
// The headers only declare; AppKit is not linked. Linking it would make
// every agw-token run load AppKit at start, about 0.6 ms on a call that
// otherwise takes 4. agwTrayLoad opens it when the tray starts, and the
// code below reaches its classes through objc_getClass, never by name.
#import <Cocoa/Cocoa.h>

extern void agwTrayClicked(int item);

static id agwClass(const char *name) {
	return (id)objc_getClass(name);
}

static id agwStr(const char *s) {
	return [agwClass("NSString") stringWithUTF8String:s];
}

static int agwTrayLoad(void) {
	return dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", RTLD_LAZY) != NULL;
}

@interface AgwTrayTarget : NSObject
- (void)clicked:(id)sender;
@end

@implementation AgwTrayTarget
- (void)clicked:(id)sender {
	agwTrayClicked((int)[sender tag]);
}
@end

// The objects live as long as the process; nothing releases them.
static id agwApp;
static id agwItem;
static id agwStatusLine;
static id agwSignOut;
static id agwShowToken;
static id agwTarget;

static id agwAdd(id menu, const char *label, int tag) {
	id mi = [[agwClass("NSMenuItem") alloc] initWithTitle:agwStr(label)
		action:@selector(clicked:) keyEquivalent:agwStr("")];
	[mi setTag:tag];
	[mi setTarget:agwTarget];
	[menu addItem:mi];
	return mi;
}

// agwTraySet shows a new state. It may be called from any thread; the
// change happens on the main thread.
static void agwTraySet(const void *png, int len, const char *status, int signedIn) {
	id data = [[agwClass("NSData") alloc] initWithBytes:png length:len];
	id text = [[agwClass("NSString") alloc] initWithUTF8String:status];
	dispatch_async(dispatch_get_main_queue(), ^{
		id img = [[agwClass("NSImage") alloc] initWithData:data];
		[img setSize:NSMakeSize(18, 18)];
		// A template image follows the menu bar's light or dark look.
		[img setTemplate:YES];
		[[agwItem button] setImage:img];
		[img release];
		[agwStatusLine setTitle:text];
		[agwSignOut setEnabled:signedIn ? YES : NO];
		[agwShowToken setEnabled:signedIn ? YES : NO];
		[data release];
		[text release];
	});
}

// agwTrayRun sets up the status item and runs the application until
// agwTrayStop. It must be called on the main thread.
// The tags are the Item values.
static void agwTrayRun(const char *title, const char *signIn, const char *signOut, const char *showToken, const char *openLog, const char *quit) {
	@autoreleasepool {
		agwApp = [agwClass("NSApplication") sharedApplication];
		// A menu bar extra only: no Dock icon, no app menu.
		[agwApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		agwTarget = [[AgwTrayTarget alloc] init];
		agwItem = [[[agwClass("NSStatusBar") systemStatusBar] statusItemWithLength:NSSquareStatusItemLength] retain];
		[[agwItem button] setToolTip:agwStr(title)];

		id menu = [[agwClass("NSMenu") alloc] init];
		[menu setAutoenablesItems:NO];
		agwStatusLine = [[agwClass("NSMenuItem") alloc] initWithTitle:agwStr("") action:nil keyEquivalent:agwStr("")];
		[agwStatusLine setEnabled:NO];
		[menu addItem:agwStatusLine];
		[menu addItem:[agwClass("NSMenuItem") separatorItem]];
		agwAdd(menu, signIn, 1);
		agwSignOut = agwAdd(menu, signOut, 2);
		agwShowToken = agwAdd(menu, showToken, 3);
		agwAdd(menu, openLog, 4);
		[menu addItem:[agwClass("NSMenuItem") separatorItem]];
		agwAdd(menu, quit, 5);
		[agwItem setMenu:menu];
	}
	[agwApp run];
	[[agwClass("NSStatusBar") systemStatusBar] removeStatusItem:agwItem];
}

// agwShowText shows an alert with the body in a scrollable, selectable,
// fixed-width text view. It returns at once; the alert runs on the main
// thread until the user closes it.
static void agwShowText(const char *title, const char *info, const char *body, const void *png, int len) {
	id data = [[agwClass("NSData") alloc] initWithBytes:png length:len];
	id t = [[agwClass("NSString") alloc] initWithUTF8String:title];
	id i = [[agwClass("NSString") alloc] initWithUTF8String:info];
	id b = [[agwClass("NSString") alloc] initWithUTF8String:body];
	dispatch_async(dispatch_get_main_queue(), ^{
		// An accessory app is never frontmost by itself.
		[agwApp activateIgnoringOtherApps:YES];
		id alert = [[agwClass("NSAlert") alloc] init];
		// Without an app bundle the alert would show a generic icon.
		id img = [[agwClass("NSImage") alloc] initWithData:data];
		[alert setIcon:img];
		[img release];
		[data release];
		[alert setMessageText:t];
		[alert setInformativeText:i];
		[alert addButtonWithTitle:agwStr("OK")];
		id scroll = [[agwClass("NSScrollView") alloc] initWithFrame:NSMakeRect(0, 0, 560, 380)];
		[scroll setHasVerticalScroller:YES];
		[scroll setBorderType:NSBezelBorder];
		id tv = [[agwClass("NSTextView") alloc] initWithFrame:NSMakeRect(0, 0, 560, 380)];
		[tv setEditable:NO];
		[tv setSelectable:YES];
		[tv setFont:[agwClass("NSFont") userFixedPitchFontOfSize:12]];
		[tv setString:b];
		[scroll setDocumentView:tv];
		[alert setAccessoryView:scroll];
		[[alert window] setInitialFirstResponder:tv];
		[alert runModal];
		[tv release];
		[scroll release];
		[alert release];
		[t release];
		[i release];
		[b release];
	});
}

static void agwTrayStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[agwApp stop:nil];
		// stop takes effect after the next event, so send one.
		id e = [agwClass("NSEvent") otherEventWithType:NSEventTypeApplicationDefined location:NSMakePoint(0, 0)
			modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
		[agwApp postEvent:e atStart:YES];
	});
}
*/
import "C"

import (
	"context"
	"runtime"
	"unsafe"
)

func init() {
	// Cocoa only works on the main thread, and the main goroutine starts
	// there. Keep it there so Run, called from main, can use it. This is the
	// tray's only cost when it is not used.
	runtime.LockOSThread()
}

func run(ctx context.Context, o Options) error {
	if C.agwTrayLoad() == 0 {
		return ErrUnavailable
	}
	clickMu.Lock()
	onClick = o.OnClick
	clickMu.Unlock()

	cstr := func(s string) *C.char { return C.CString(s) }
	title, signIn, signOut := cstr(o.Title), cstr(menuLabels[ItemSignIn]), cstr(menuLabels[ItemSignOut])
	showToken, openLog, quit := cstr(menuLabels[ItemShowToken]), cstr(menuLabels[ItemOpenLog]), cstr(menuLabels[ItemQuit])
	defer func() {
		for _, p := range []*C.char{title, signIn, signOut, showToken, openLog, quit} {
			C.free(unsafe.Pointer(p))
		}
	}()

	set := func(s State) {
		img := iconPNG(s.Icon, 36, true)
		status := C.CString(s.Status)
		defer C.free(unsafe.Pointer(status))
		signedIn := C.int(0)
		if s.SignedIn {
			signedIn = 1
		}
		// agwTraySet copies the bytes before returning.
		C.agwTraySet(unsafe.Pointer(&img[0]), C.int(len(img)), status, signedIn)
	}
	// Queued on the main thread, so it runs once the application does.
	set(o.Initial)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-o.Updates:
				set(s)
			case <-ctx.Done():
				C.agwTrayStop()
				return
			case <-done:
				return
			}
		}
	}()
	C.agwTrayRun(title, signIn, signOut, showToken, openLog, quit)
	close(done)
	return nil
}

func showText(title, info, text string) error {
	if C.agwTrayLoad() == 0 {
		return ErrUnavailable
	}
	t, i, b := C.CString(title), C.CString(info), C.CString(text)
	defer func() {
		for _, p := range []*C.char{t, i, b} {
			C.free(unsafe.Pointer(p))
		}
	}()
	icon := iconPNG(IconSignedIn, 128, false)
	// agwShowText copies the strings and bytes before returning.
	C.agwShowText(t, i, b, unsafe.Pointer(&icon[0]), C.int(len(icon)))
	return nil
}
