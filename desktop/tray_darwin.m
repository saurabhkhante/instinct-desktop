//go:build darwin

// Objective-C half of tray_darwin.go (kept separate because cgo compiles a
// preamble twice when the file has //export functions).
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>

#include "_cgo_export.h"

@interface InstinctTrayTarget : NSObject
- (void)act:(id)sender;
@end
@implementation InstinctTrayTarget
- (void)act:(id)sender { goTrayAction((int)[sender tag]); }
@end

static NSStatusItem *instinctItem;
static InstinctTrayTarget *instinctTarget;
static EventHotKeyRef instinctHotKey;

static OSStatus instinctHotKeyHandler(EventHandlerCallRef next, EventRef ev, void *ud) {
	goTrayAction(100);
	return noErr;
}

static NSMenuItem *instinctMenuItem(NSString *title, NSInteger tag, NSString *key, NSEventModifierFlags mods) {
	NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:title action:@selector(act:) keyEquivalent:key];
	it.tag = tag;
	it.target = instinctTarget;
	it.keyEquivalentModifierMask = mods;
	return it;
}

// Menu-bar icon plus a system-wide ⌃⌥I hotkey. Runs on the main thread.
void instinctSetupTray(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (instinctItem != nil) return;
		instinctTarget = [InstinctTrayTarget new];
		instinctItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
		NSImage *img = [NSImage imageWithSystemSymbolName:@"bubble.left.and.bubble.right.fill" accessibilityDescription:@"Instinct"];
		if (img != nil) {
			[img setTemplate:YES];
			instinctItem.button.image = img;
		} else {
			instinctItem.button.title = @"Instinct";
		}
		instinctItem.button.toolTip = @"Instinct Desktop";

		NSMenu *m = [NSMenu new];
		[m addItem:instinctMenuItem(@"Show Instinct", 1, @"i", NSEventModifierFlagControl | NSEventModifierFlagOption)];
		[m addItem:instinctMenuItem(@"Reconnect", 2, @"", 0)];
		[m addItem:[NSMenuItem separatorItem]];
		[m addItem:instinctMenuItem(@"Quit Instinct Desktop", 3, @"q", NSEventModifierFlagCommand)];
		instinctItem.menu = m;

		EventTypeSpec spec = { kEventClassKeyboard, kEventHotKeyPressed };
		InstallApplicationEventHandler(&instinctHotKeyHandler, 1, &spec, NULL, NULL);
		EventHotKeyID hkid = { 'INST', 1 };
		// If another app already owns the combination this just fails; the menu still works.
		RegisterEventHotKey(kVK_ANSI_I, controlKey | optionKey, hkid, GetApplicationEventTarget(), 0, &instinctHotKey);
	});
}

void instinctActivate(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp activateIgnoringOtherApps:YES];
	});
}

// Called off the main thread only.
int instinctIsFrontmost(void) {
	__block BOOL front = NO;
	dispatch_sync(dispatch_get_main_queue(), ^{
		NSWindow *w = [NSApp keyWindow];
		front = [NSApp isActive] && w != nil && [w isVisible] && ![w isMiniaturized];
	});
	return front ? 1 : 0;
}

void instinctHideApp(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp hide:nil];
	});
}
