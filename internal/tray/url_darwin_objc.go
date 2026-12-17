//go:build darwin && cgo

package tray

// The Objective-C side lives in its own file: a cgo file with //export may
// only declare C functions, not define them.

/*
#import <Cocoa/Cocoa.h>

extern void k2nURLOpened(void);

@interface K2NURLHandler : NSObject
@end

@implementation K2NURLHandler
- (void)handle:(NSAppleEventDescriptor *)event withReply:(NSAppleEventDescriptor *)reply {
	k2nURLOpened();
}
@end

static K2NURLHandler *k2nHandler;

// 'GURL' is both kInternetEventClass and kAEGetURL.
void k2nListenForURLs(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		k2nHandler = [K2NURLHandler new];
		[[NSAppleEventManager sharedAppleEventManager] setEventHandler:k2nHandler
			andSelector:@selector(handle:withReply:)
			forEventClass:0x4755524C
			andEventID:0x4755524C];
	});
}
*/
import "C"
