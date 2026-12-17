//go:build darwin

// Objective-C half of tray_darwin.go (kept separate because cgo compiles a
// preamble twice when the file has //export functions).
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>

#include "_cgo_export.h"

@interface InstinctTrayTarget : NSObject
- (void)act:(id)sender;
- (void)click:(id)sender;
@end

static NSStatusItem *instinctItem;
static NSMenu *instinctMenu;

@implementation InstinctTrayTarget
- (void)act:(id)sender { goTrayAction((int)[sender tag]); }
// Left click opens the chat; right click (or control-click) shows the menu.
- (void)click:(id)sender {
	NSEvent *e = [NSApp currentEvent];
	BOOL wantsMenu = e.type == NSEventTypeRightMouseUp || (e.modifierFlags & NSEventModifierFlagControl);
	if (wantsMenu) {
		instinctItem.menu = instinctMenu;
		[instinctItem.button performClick:nil];
		instinctItem.menu = nil;
		return;
	}
	goTrayAction(4);
}
@end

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

// 1 once the shortcut is ours, 0 if another app holds it, -1 before we know.
static int instinctHotKeyState = -1;
int instinctHotKeyOK(void) { return instinctHotKeyState; }

// Menu-bar icon plus a system-wide ⌃⌥I hotkey. Runs on the main thread.
void instinctSetupTray(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (instinctItem != nil) return;
		instinctTarget = [InstinctTrayTarget new];
		instinctItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
		// The app's mark, drawn small: two orbits, a sun and two worlds.
		NSImage *img = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:YES drawingHandler:^BOOL(NSRect r) {
			[[NSColor blackColor] set];
			void (^ring)(CGFloat) = ^(CGFloat rad) {
				NSBezierPath *p = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(9 - rad, 9 - rad, rad * 2, rad * 2)];
				p.lineWidth = 1.1;
				[p stroke];
			};
			void (^dot)(CGFloat, CGFloat, CGFloat) = ^(CGFloat x, CGFloat y, CGFloat rad) {
				[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(x - rad, y - rad, rad * 2, rad * 2)] fill];
			};
			ring(4.2);
			ring(7.3);
			dot(9, 9, 1.7);
			dot(13.0, 10.4, 1.5);
			dot(3.1, 4.8, 1.7);
			return YES;
		}];
		img.accessibilityDescription = @"Instinct";
		if (img != nil) {
			[img setTemplate:YES];
			instinctItem.button.image = img;
		} else {
			instinctItem.button.title = @"Instinct";
		}
		instinctItem.button.toolTip = @"Instinct (right-click for more)";
		instinctItem.button.target = instinctTarget;
		instinctItem.button.action = @selector(click:);
		[instinctItem.button sendActionOn:NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp];

		NSMenu *m = [NSMenu new];
		[m addItem:instinctMenuItem(@"Show Instinct", 1, @"i", NSEventModifierFlagControl | NSEventModifierFlagOption)];
		[m addItem:instinctMenuItem(@"Reconnect", 2, @"", 0)];
		[m addItem:[NSMenuItem separatorItem]];
		[m addItem:instinctMenuItem(@"Quit Instinct Desktop", 3, @"q", NSEventModifierFlagCommand)];
		instinctMenu = m;

		EventTypeSpec spec = { kEventClassKeyboard, kEventHotKeyPressed };
		InstallApplicationEventHandler(&instinctHotKeyHandler, 1, &spec, NULL, NULL);
		EventHotKeyID hkid = { 'INST', 1 };
		// If another app already owns the combination this just fails; the menu still works.
		OSStatus st = RegisterEventHotKey(kVK_ANSI_I, controlKey | optionKey, hkid, GetApplicationEventTarget(), 0, &instinctHotKey);
		instinctHotKeyState = (st == noErr) ? 1 : 0;
		NSLog(@"Instinct: global shortcut %@", st == noErr ? @"registered" : @"not available");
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

// The chat window (not the status item's own window).
static NSWindow *instinctChatWindow(void) {
	for (NSWindow *w in [NSApp windows]) {
		if ((w.styleMask & NSWindowStyleMaskTitled) && w.contentView != nil && w.canBecomeKeyWindow) return w;
	}
	return nil;
}

// Drops the chat window down under the menu-bar icon, like a popover, and
// keeps it above other windows. Right after launch the icon has no position
// yet, so wait briefly and try again.
static void instinctPlace(int width, int height, int triesLeft) {
	NSWindow *w = instinctChatWindow();
	NSWindow *anchor = instinctItem.button.window;
	NSScreen *screen = anchor.screen ?: [NSScreen mainScreen];
	NSRect vis = screen.visibleFrame;
	BOOL anchored = anchor != nil && anchor.frame.size.width > 0 && NSMinY(anchor.frame) > NSMidY(vis);
	if ((w == nil || !anchored) && triesLeft > 0) {
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.25 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			instinctPlace(width, height, triesLeft - 1);
		});
		return;
	}
	if (w == nil) return;
	if (w.styleMask & NSWindowStyleMaskFullScreen) [w toggleFullScreen:nil];
	CGFloat h = MIN((CGFloat)height, vis.size.height - 16);
	CGFloat x = NSMaxX(vis) - width - 8;
	CGFloat top = NSMaxY(vis) - 6;
	if (anchored) {
		x = NSMidX(anchor.frame) - width / 2.0;
		top = MIN(top, NSMinY(anchor.frame) - 6);
	}
	x = MAX(NSMinX(vis) + 8, MIN(x, NSMaxX(vis) - width - 8));
	[w setFrame:NSMakeRect(x, top - h, width, h) display:YES animate:NO];
	[w setLevel:NSFloatingWindowLevel];
	// Come to whichever desktop is showing, including over a full-screen app.
	w.collectionBehavior = NSWindowCollectionBehaviorMoveToActiveSpace | NSWindowCollectionBehaviorFullScreenAuxiliary;
	[NSApp unhide:nil];
	[w makeKeyAndOrderFront:nil];
	[NSApp activateIgnoringOtherApps:YES];
}

void instinctPlaceUnderTray(int width, int height) {
	dispatch_async(dispatch_get_main_queue(), ^{
		instinctPlace(width, height, 8);
	});
}

void instinctNormalLevel(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *w = instinctChatWindow();
		[w setLevel:NSNormalWindowLevel];
		w.collectionBehavior = NSWindowCollectionBehaviorDefault | NSWindowCollectionBehaviorFullScreenPrimary;
	});
}
