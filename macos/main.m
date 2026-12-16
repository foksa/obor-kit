/* The obor app. macos/obor.app/Contents/Resources/obor.icns is made from macos/icon.svg (no build step;
   the .icns is committed) with headless Chrome, whose transparent background keeps the corners outside the
   tile transparent, and iconutil, from the repo root:
     chrome="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
     tmp=$(mktemp -d); set=$tmp/obor.iconset; mkdir -p "$set"
     for s in 128 256 512 1024; do
       printf '<!doctype html><style>html,body{margin:0;background:transparent}img{display:block}</style><img src="file://%s/macos/icon.svg" width="%s" height="%s">' "$PWD" "$s" "$s" > "$tmp/wrap.html"
       case $s in 128) n=icon_128x128.png;; 256) n=icon_256x256.png;; 512) n=icon_512x512.png;; 1024) n=icon_512x512@2x.png;; esac
       "$chrome" --headless=new --disable-gpu --hide-scrollbars --default-background-color=00000000 --window-size=$s,$s --screenshot="$set/$n" "file://$tmp/wrap.html"
     done
     iconutil -c icns "$set" -o macos/obor.app/Contents/Resources/obor.icns
   Only the 128, 256, 512 and 1024 px images go in (no 16 or 32: macOS shrinks those onto a grey tile). */

/* The obor app: the page's door and obor's notifications under obor's own name and icon. Three launches, told apart
   by what arrives first after launch:
     an icon click   (no URL and no notification click within moments of launch, or a reopen of the running app):
                     `obor web open --alert`, the install page when obor is gone; the app quits
     a URL           obor://notify?v=1&id=<32 hex>: the spool note $HOME/.obor/notify/<id>.json is read, deleted
                     and posted;
                     obor://withdraw?v=1&id=<32 hex>: the spool key file is read, deleted and the note with that
                     key removes its delivered and pending requests, showing nothing; the app quits when its
                     work is done (it is relaunched per note)
     a notification click   the note's target page: `obor web open --alert [--target <kind> <project> <id>]`; the app
                     quits
   The notification delegate is set before anything else at launch: a click that launched the app is delivered at once.
   Status ($HOME/.obor/notify/status.json) says what the user allowed, for the sender. */
#import <AppKit/AppKit.h>
#import <UserNotifications/UserNotifications.h>
#include <errno.h>
#include <fcntl.h>
#include <sys/stat.h>
#include <unistd.h>

/* Where a click leads when obor is not installed any more and the app still is. */
#define OBOR_INSTALL_URL @"https://github.com/foksa/obor-kit#install"

/* A note is a few hundred bytes; a file larger than this is not one. */
#define NOTE_MAX_BYTES (64 * 1024)

/* How long after launch an event that launched the app (a URL, a notification click) may take to arrive; none
   within it means an icon click. */
#define LAUNCH_EVENT_WAIT 1.5

static NSString *spoolDir(void) {
  return [NSHomeDirectory() stringByAppendingPathComponent:@".obor/notify"];
}

/* valid_id: 32 lowercase hex characters. */
static BOOL validID(NSString *s) {
  if (s.length != 32) return NO;
  for (NSUInteger i = 0; i < s.length; i++) {
    unichar c = [s characterAtIndex:i];
    if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) return NO;
  }
  return YES;
}

/* urlID: the id of obor://<host>?v=1&id=<32 hex>, nil for any other URL (another host, a path, a further or a
   repeated query item, another version). A web page can open the link but supplies nothing else. */
static NSString *urlID(NSString *s, NSString *host) {
  NSURLComponents *u = s.length > 0 ? [NSURLComponents componentsWithString:s] : nil;
  if (u == nil || ![u.scheme.lowercaseString isEqualToString:@"obor"] || ![u.host isEqualToString:host]) return nil;
  if (u.path.length > 0 || u.user != nil || u.password != nil || u.port != nil || u.fragment != nil) return nil;
  NSArray<NSURLQueryItem *> *items = u.queryItems;
  if (items.count != 2) return nil;
  NSString *v = nil, *ident = nil;
  for (NSURLQueryItem *q in items) {
    if ([q.name isEqualToString:@"v"] && v == nil) {
      v = q.value;
    } else if ([q.name isEqualToString:@"id"] && ident == nil) {
      ident = q.value;
    } else {
      return nil;
    }
  }
  if (![v isEqualToString:@"1"] || !validID(ident)) return nil;
  return ident;
}

/* takeNote: reads and deletes the spool note <id>.json, returning its parsed JSON; nil when it is missing, not a
   regular file of the user's with mode 0600 (opened with O_NOFOLLOW), too large or not JSON. A file that is there
   is deleted whatever it holds. */
static NSDictionary *takeNote(NSString *ident) {
  NSString *path = [spoolDir() stringByAppendingPathComponent:[ident stringByAppendingString:@".json"]];
  const char *p = path.fileSystemRepresentation;
  int fd = open(p, O_RDONLY | O_NOFOLLOW | O_CLOEXEC | O_NONBLOCK);
  if (fd < 0) {
    if (errno != ENOENT) unlink(p); /* a symlink is removed itself, never followed */
    return nil;
  }
  NSData *data = nil;
  struct stat st;
  if (fstat(fd, &st) == 0 && S_ISREG(st.st_mode) && st.st_uid == getuid() && (st.st_mode & 07777) == 0600 &&
      st.st_size <= NOTE_MAX_BYTES) {
    NSMutableData *buf = [NSMutableData dataWithLength:(NSUInteger)st.st_size];
    ssize_t n = 0, got;
    while ((NSUInteger)n < buf.length && (got = read(fd, (char *)buf.mutableBytes + n, buf.length - (NSUInteger)n)) > 0) {
      n += got;
    }
    if ((NSUInteger)n == buf.length) data = buf;
  }
  close(fd);
  unlink(p);
  if (data == nil) return nil;
  id j = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
  return [j isKindOfClass:[NSDictionary class]] ? j : nil;
}

static NSString *stringField(NSDictionary *d, NSString *k) {
  id v = d[k];
  return [v isKindOfClass:[NSString class]] ? v : nil;
}

/* targetValid: a target's rule, for a note and for a click. Kind t or a: a project and an id. Kind p: a project and an
   empty id (a project's page has no id). The empty kind: neither. Anything else is not valid. */
static BOOL targetValid(NSString *kind, NSString *project, NSString *tid) {
  if ([kind isEqualToString:@""]) return project.length == 0 && tid.length == 0;
  if ([kind isEqualToString:@"t"] || [kind isEqualToString:@"a"]) return project.length > 0 && tid.length > 0;
  if ([kind isEqualToString:@"p"]) return project.length > 0 && tid.length == 0;
  return NO;
}

/* parseNote: the note's fields checked (version 1, strings where strings belong, a target that targetValid accepts,
   not expired); nil when it is expired or malformed. */
static NSDictionary *parseNote(NSDictionary *j) {
  id v = j[@"v"], exp = j[@"expires"];
  if (![v isKindOfClass:[NSNumber class]] || [v integerValue] != 1) return nil;
  if (![exp isKindOfClass:[NSNumber class]] || [exp doubleValue] <= [NSDate date].timeIntervalSince1970) return nil;
  NSString *key = stringField(j, @"key"), *group = stringField(j, @"group"), *title = stringField(j, @"title"),
           *body = stringField(j, @"body");
  if (key == nil || group == nil || title == nil || body == nil || (title.length == 0 && body.length == 0)) return nil;
  NSDictionary *t = j[@"target"];
  if (![t isKindOfClass:[NSDictionary class]]) return nil;
  NSString *kind = stringField(t, @"kind"), *project = stringField(t, @"project"), *tid = stringField(t, @"id");
  if (kind == nil || project == nil || tid == nil) return nil;
  if (!targetValid(kind, project, tid)) return nil;
  return @{@"key" : key, @"group" : group, @"title" : title, @"body" : body, @"kind" : kind, @"project" : project, @"id" : tid};
}

/* parseWithdraw: the withdraw file's fields checked (version 1, an unexpired timestamp, a non-empty key); nil when
   it is expired or malformed. */
static NSString *parseWithdraw(NSDictionary *j) {
  id v = j[@"v"], exp = j[@"expires"];
  if (![v isKindOfClass:[NSNumber class]] || [v integerValue] != 1) return nil;
  if (![exp isKindOfClass:[NSNumber class]] || [exp doubleValue] <= [NSDate date].timeIntervalSince1970) return nil;
  NSString *key = stringField(j, @"key");
  return key.length > 0 ? key : nil;
}

/* writeStatus: status.json, 0600, written to a temp name and renamed into place. */
static void writeStatus(UNAuthorizationStatus s) {
  NSString *name = @"notDetermined";
  switch (s) {
    case UNAuthorizationStatusDenied: name = @"denied"; break;
    case UNAuthorizationStatusAuthorized: name = @"authorized"; break;
    case UNAuthorizationStatusProvisional: name = @"provisional"; break;
    default: break;
  }
  NSDictionary *d = @{@"v" : @1, @"authorization" : name, @"updated" : @((long long)[NSDate date].timeIntervalSince1970)};
  NSData *data = [NSJSONSerialization dataWithJSONObject:d options:0 error:nil];
  if (data == nil) return;
  NSString *dir = spoolDir();
  mkdir(dir.fileSystemRepresentation, 0700); /* the sender creates it; one that is not there yet is made the same */
  NSString *tmp = [dir stringByAppendingPathComponent:[NSString stringWithFormat:@".status.%d.tmp", getpid()]];
  int fd = open(tmp.fileSystemRepresentation, O_WRONLY | O_CREAT | O_TRUNC | O_NOFOLLOW | O_CLOEXEC, 0600);
  if (fd < 0) return;
  BOOL ok = write(fd, data.bytes, data.length) == (ssize_t)data.length && fchmod(fd, 0600) == 0;
  close(fd);
  if (!ok || rename(tmp.fileSystemRepresentation, [dir stringByAppendingPathComponent:@"status.json"].fileSystemRepresentation) != 0) {
    unlink(tmp.fileSystemRepresentation);
  }
}

@interface OborApp : NSObject <NSApplicationDelegate, UNUserNotificationCenterDelegate>
@property BOOL gotEvent;  /* a URL, a notification click or a reopen came: not (only) an icon click */
@property NSInteger pending;  /* work in flight; the app quits when it is done */
@end

@implementation OborApp

- (void)applicationWillFinishLaunching:(NSNotification *)n {
  /* First of all: a click that launched the app is delivered to the delegate right after, a URL to the handler. */
  UNUserNotificationCenter.currentNotificationCenter.delegate = self;
  [[NSAppleEventManager sharedAppleEventManager] setEventHandler:self
                                                     andSelector:@selector(handleURL:withReply:)
                                                   forEventClass:kInternetEventClass
                                                      andEventID:kAEGetURL];
}

- (void)applicationDidFinishLaunching:(NSNotification *)n {
  [UNUserNotificationCenter.currentNotificationCenter
      getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *s) {
        writeStatus(s.authorizationStatus);
      }];
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(LAUNCH_EVENT_WAIT * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
    if (!self.gotEvent) [self iconClick];
  });
}

/* A click on the icon of the running app. */
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)flag {
  [self iconClick];
  return NO;
}

- (void)iconClick {
  self.gotEvent = YES;
  [self begin];
  if (![self runWebOpenWithKind:@"" project:@"" id:@"" done:^{ [self end]; }]) {
    [[NSWorkspace sharedWorkspace] openURL:[NSURL URLWithString:OBOR_INSTALL_URL]];
    [self end];
  }
}

- (void)begin {
  self.pending++;
}

- (void)end {
  if (--self.pending <= 0) [NSApp terminate:nil];
}

/* runWebOpen: `obor from ~/.obor/kit web open --alert [--target <kind> <project> <id>]`, as the app has always run it
   on a click. NO when there is no obor or kit shim to start (obor from replaces itself with the kit's shim: without
   one it could only fail, with no alert); done runs when obor has ended. */
- (BOOL)runWebOpenWithKind:(NSString *)kind project:(NSString *)project id:(NSString *)tid done:(void (^)(void))done {
  NSString *home = NSHomeDirectory();
  if (home.length == 0) return NO;
  NSString *obor = [home stringByAppendingPathComponent:@".obor/bin/obor"];
  NSString *kit = [home stringByAppendingPathComponent:@".obor/kit"];
  if (access([kit stringByAppendingPathComponent:@"bin/obor"].fileSystemRepresentation, X_OK) != 0) return NO;
  NSMutableArray *args = [@[ @"from", kit, @"web", @"open", @"--alert" ] mutableCopy];
  if (kind.length > 0) {
    [args addObjectsFromArray:@[ @"--target", kind, project ]];
    if (tid.length > 0) [args addObject:tid]; /* a project's page takes no id token */
  }
  NSTask *task = [[NSTask alloc] init];
  task.executableURL = [NSURL fileURLWithPath:obor];
  task.arguments = args;
  task.terminationHandler = ^(NSTask *t) { dispatch_async(dispatch_get_main_queue(), done); };
  NSError *err = nil;
  return [task launchAndReturnError:&err];
}

- (void)handleURL:(NSAppleEventDescriptor *)event withReply:(NSAppleEventDescriptor *)reply {
  self.gotEvent = YES;
  NSString *url = [[event paramDescriptorForKeyword:keyDirectObject] stringValue];
  NSString *withdrawID = urlID(url, @"withdraw");
  NSString *ident = withdrawID == nil ? urlID(url, @"notify") : nil;
  [self begin];
  if (withdrawID != nil) {
    NSDictionary *j = takeNote(withdrawID);
    NSString *key = j != nil ? parseWithdraw(j) : nil;
    if (key != nil) [self withdraw:key];
    [self end];
    return;
  }
  if (ident == nil) {
    [self end];
    return;
  }
  NSDictionary *j = takeNote(ident);
  NSDictionary *note = j != nil ? parseNote(j) : nil;
  if (note == nil) {
    [self end];
    return;
  }
  UNUserNotificationCenter *c = UNUserNotificationCenter.currentNotificationCenter;
  /* The first note asks (alert, sound); once answered this returns at once with the answer. */
  [c requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
                   completionHandler:^(BOOL granted, NSError *err) {
                     [c getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *s) {
                       writeStatus(s.authorizationStatus);
                       dispatch_async(dispatch_get_main_queue(), ^{ [self post:note allowed:granted]; });
                     }];
                   }];
}

/* withdraw: removes the note shown under key from Notification Center, delivered and pending (a note's request
   identifier is its key), and shows nothing. */
- (void)withdraw:(NSString *)key {
  UNUserNotificationCenter *c = UNUserNotificationCenter.currentNotificationCenter;
  [c removeDeliveredNotificationsWithIdentifiers:@[ key ]];
  [c removePendingNotificationRequestsWithIdentifiers:@[ key ]];
}

- (void)post:(NSDictionary *)note allowed:(BOOL)allowed {
  if (!allowed) {
    [self end];
    return;
  }
  UNMutableNotificationContent *content = [[UNMutableNotificationContent alloc] init];
  content.title = note[@"title"];
  content.body = note[@"body"];
  content.threadIdentifier = note[@"group"];
  content.sound = [UNNotificationSound defaultSound];
  content.userInfo = @{@"kind" : note[@"kind"], @"project" : note[@"project"], @"id" : note[@"id"]};
  NSString *key = note[@"key"];
  if (key.length == 0) key = [NSUUID UUID].UUIDString;
  UNNotificationRequest *r = [UNNotificationRequest requestWithIdentifier:key content:content trigger:nil];
  [UNUserNotificationCenter.currentNotificationCenter addNotificationRequest:r
                                                       withCompletionHandler:^(NSError *err) {
                                                         dispatch_async(dispatch_get_main_queue(), ^{ [self end]; });
                                                       }];
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)c
       willPresentNotification:(UNNotification *)n
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
  done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList | UNNotificationPresentationOptionSound);
}

/* A click on a note, also the one that launched the app: its page opens. A note's own target decides the page; the
   default action is the click (a dismissal is not one). */
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
    didReceiveNotificationResponse:(UNNotificationResponse *)resp
             withCompletionHandler:(void (^)(void))done {
  self.gotEvent = YES;
  if (![resp.actionIdentifier isEqualToString:UNNotificationDefaultActionIdentifier]) {
    done();
    return;
  }
  NSDictionary *u = resp.notification.request.content.userInfo;
  NSString *kind = stringField(u, @"kind") ?: @"", *project = stringField(u, @"project") ?: @"",
           *tid = stringField(u, @"id") ?: @"";
  if (!targetValid(kind, project, tid)) {
    kind = project = tid = @"";
  }
  [self begin];
  if (![self runWebOpenWithKind:kind project:project id:tid done:^{ [self end]; }]) {
    [self end];
  }
  done();
}

@end

int main(int argc, const char *argv[]) {
  @autoreleasepool {
    NSApplication *app = NSApplication.sharedApplication;
    OborApp *d = [[OborApp alloc] init];
    app.delegate = d;
    [app run];
  }
  return 0;
}
