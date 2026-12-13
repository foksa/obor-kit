// obor probe: a scratch app that answers how macOS notifications behave for an app with its own bundle id.
// It logs every event with a timestamp to ~/Library/Logs/obor-probe.log. Not shipped; docs/research/notify-probe.md
// has the owner's steps.
//   obor-probe://post?id=<id>&n=<n>   posts a notification with identifier <id> and the text "probe <n>"
//   obor-probe://quit                 quits
#import <AppKit/AppKit.h>
#import <UserNotifications/UserNotifications.h>

static NSString *logPath(void) {
  return [NSHomeDirectory() stringByAppendingPathComponent:@"Library/Logs/obor-probe.log"];
}

static void plog(NSString *fmt, ...) NS_FORMAT_FUNCTION(1, 2);
static void plog(NSString *fmt, ...) {
  va_list ap;
  va_start(ap, fmt);
  NSString *msg = [[NSString alloc] initWithFormat:fmt arguments:ap];
  va_end(ap);
  NSDateFormatter *f = [[NSDateFormatter alloc] init];
  f.dateFormat = @"yyyy-MM-dd'T'HH:mm:ss.SSSZZZZZ";
  NSString *line = [NSString stringWithFormat:@"%@ pid=%d %@\n", [f stringFromDate:[NSDate date]], getpid(), msg];
  NSFileHandle *h = [NSFileHandle fileHandleForWritingAtPath:logPath()];
  if (h == nil) {
    [[NSFileManager defaultManager] createFileAtPath:logPath() contents:nil attributes:nil];
    h = [NSFileHandle fileHandleForWritingAtPath:logPath()];
  }
  [h seekToEndOfFile];
  [h writeData:[line dataUsingEncoding:NSUTF8StringEncoding]];
  [h closeFile];
}

@interface Probe : NSObject <NSApplicationDelegate, UNUserNotificationCenterDelegate>
// first: the first event after launch (url, notification click or reopen); empty until one arrives.
@property(copy) NSString *first;
@end

@implementation Probe

- (void)note:(NSString *)kind {
  if (self.first == nil) {
    self.first = kind;
  }
}

- (void)applicationWillFinishLaunching:(NSNotification *)n {
  // The delegate and the URL handler are set before launch finishes: a click or a URL that launched the app is
  // delivered right after.
  UNUserNotificationCenter.currentNotificationCenter.delegate = self;
  [[NSAppleEventManager sharedAppleEventManager] setEventHandler:self
                                                     andSelector:@selector(handleURL:withReply:)
                                                   forEventClass:kInternetEventClass
                                                      andEventID:kAEGetURL];
}

- (void)applicationDidFinishLaunching:(NSNotification *)n {
  plog(@"launch: bundle=%@ args=%@", NSBundle.mainBundle.bundleIdentifier, NSProcessInfo.processInfo.arguments);
  UNUserNotificationCenter *c = UNUserNotificationCenter.currentNotificationCenter;
  [c requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
                   completionHandler:^(BOOL granted, NSError *err) {
                     plog(@"requestAuthorization: granted=%d error=%@", granted, err);
                   }];
  [c getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *s) {
    plog(@"settings: authorization=%ld alert=%ld sound=%ld style=%ld", (long)s.authorizationStatus,
         (long)s.alertSetting, (long)s.soundSetting, (long)s.alertStyle);
  }];
  // A URL or a notification click that launched the app arrives within moments of launch; none means the icon.
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.5 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
    plog(@"launched by: %@", self.first ?: @"icon click (no url, no notification click within 1.5s)");
  });
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)flag {
  plog(@"reopen: icon click on the running app");
  [self note:@"reopen (icon click)"];
  return NO;
}

- (void)handleURL:(NSAppleEventDescriptor *)event withReply:(NSAppleEventDescriptor *)reply {
  NSString *s = [[event paramDescriptorForKeyword:keyDirectObject] stringValue];
  plog(@"url: %@", s);
  [self note:@"url"];
  NSURLComponents *u = [NSURLComponents componentsWithString:s];
  if ([u.host isEqualToString:@"quit"]) {
    plog(@"quit");
    [NSApp terminate:nil];
    return;
  }
  if (![u.host isEqualToString:@"post"]) {
    plog(@"url ignored: unknown action %@", u.host);
    return;
  }
  NSString *ident = @"", *num = @"";
  for (NSURLQueryItem *q in u.queryItems) {
    if ([q.name isEqualToString:@"id"]) ident = q.value ?: @"";
    if ([q.name isEqualToString:@"n"]) num = q.value ?: @"";
  }
  UNMutableNotificationContent *content = [[UNMutableNotificationContent alloc] init];
  content.title = @"obor probe";
  content.body = [NSString stringWithFormat:@"probe %@", num];
  UNNotificationRequest *r = [UNNotificationRequest requestWithIdentifier:ident content:content trigger:nil];
  [UNUserNotificationCenter.currentNotificationCenter
      addNotificationRequest:r
       withCompletionHandler:^(NSError *err) {
         plog(@"post: id=%@ text=\"probe %@\" error=%@", ident, num, err);
       }];
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)c
       willPresentNotification:(UNNotification *)n
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
  plog(@"present: id=%@ body=%@", n.request.identifier, n.request.content.body);
  done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)c
    didReceiveNotificationResponse:(UNNotificationResponse *)resp
             withCompletionHandler:(void (^)(void))done {
  plog(@"notification click: id=%@ action=%@ body=%@", resp.notification.request.identifier, resp.actionIdentifier,
       resp.notification.request.content.body);
  [self note:@"notification click"];
  done();
}

@end

int main(int argc, const char *argv[]) {
  @autoreleasepool {
    NSApplication *app = NSApplication.sharedApplication;
    Probe *p = [[Probe alloc] init];
    app.delegate = p;
    [app run];
  }
  return 0;
}
