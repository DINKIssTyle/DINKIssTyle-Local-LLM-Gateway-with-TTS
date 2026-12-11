//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>

static NSDictionary *DKSTError(NSString *message) { return @{ @"error": message }; }

// Core Graphics Boolean is an unsigned byte. Boxing it directly produces a
// JSON number, whereas the Go boundary requires a JSON boolean.
static NSNumber *DKSTJSONBool(Boolean value) {
    return [NSNumber numberWithBool:(value != 0)];
}

static NSDictionary *DKSTScreenMetadata(CGRect bounds, pid_t pid, NSString *application, NSArray *windows, Boolean accessibility) {
    return @{ @"desktop_width": @(bounds.size.width), @"desktop_height": @(bounds.size.height),
        @"frontmost_pid": @(pid), @"application": application ?: @"", @"windows": windows,
        @"accessibility": DKSTJSONBool(accessibility) };
}

static NSDictionary *DKSTDisplayGeometry(CGDirectDisplayID display) {
    CGRect bounds = CGDisplayBounds(display);
    return @{ @"id": @(display), @"x": @(bounds.origin.x), @"y": @(bounds.origin.y),
        @"width": @(bounds.size.width), @"height": @(bounds.size.height), @"primary": DKSTJSONBool(display == CGMainDisplayID()) };
}

static NSString *DKSTAXStringAttr(AXUIElementRef el, CFStringRef attr) {
    CFTypeRef val = NULL;
    if (AXUIElementCopyAttributeValue(el, attr, &val) != kAXErrorSuccess || !val) return nil;
    NSString *out = nil;
    if (CFGetTypeID(val) == CFStringGetTypeID()) {
        out = [(__bridge NSString *)val copy];
    } else if (CFGetTypeID(val) == CFNumberGetTypeID()) {
        out = [(__bridge NSNumber *)val stringValue];
    }
    CFRelease(val);
    return out;
}

static BOOL DKSTAXBoolAttr(AXUIElementRef el, CFStringRef attr, BOOL fallback) {
    CFTypeRef val = NULL;
    if (AXUIElementCopyAttributeValue(el, attr, &val) != kAXErrorSuccess || !val) return fallback;
    BOOL out = fallback;
    if (CFGetTypeID(val) == CFBooleanGetTypeID()) {
        out = CFBooleanGetValue((CFBooleanRef)val) ? YES : NO;
    }
    CFRelease(val);
    return out;
}

static BOOL DKSTAXFrame(AXUIElementRef el, CGRect *outFrame) {
    CFTypeRef posRef = NULL, sizeRef = NULL;
    if (AXUIElementCopyAttributeValue(el, kAXPositionAttribute, &posRef) != kAXErrorSuccess || !posRef) return NO;
    if (AXUIElementCopyAttributeValue(el, kAXSizeAttribute, &sizeRef) != kAXErrorSuccess || !sizeRef) {
        CFRelease(posRef);
        return NO;
    }
    CGPoint pt = CGPointZero;
    CGSize sz = CGSizeZero;
    BOOL ok = (CFGetTypeID(posRef) == AXValueGetTypeID() && AXValueGetValue((AXValueRef)posRef, kAXValueCGPointType, &pt)) &&
              (CFGetTypeID(sizeRef) == AXValueGetTypeID() && AXValueGetValue((AXValueRef)sizeRef, kAXValueCGSizeType, &sz));
    CFRelease(posRef);
    CFRelease(sizeRef);
    if (!ok || sz.width < 2 || sz.height < 2) return NO;
    *outFrame = CGRectMake(pt.x, pt.y, sz.width, sz.height);
    return YES;
}

static NSString *DKSTTruncateString(NSString *s, NSUInteger maxLen) {
    if (!s) return @"";
    NSString *trimmed = [s stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if (trimmed.length <= maxLen) return trimmed;
    return [[trimmed substringToIndex:maxLen] stringByAppendingString:@"..."];
}

static NSSet<NSString *> *DKSTInteractiveAXRoles(void) {
    static NSSet<NSString *> *roles = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        roles = [NSSet setWithArray:@[
            @"AXButton", @"AXTextField", @"AXTextArea", @"AXSecureTextField",
            @"AXSearchField", @"AXLink", @"AXTab", @"AXRadioButton", @"AXCheckBox",
            @"AXPopUpButton", @"AXMenuItem", @"AXMenuButton", @"AXComboBox",
            @"AXSlider", @"AXDisclosureTriangle", @"AXStaticText",
            @"AXProgressIndicator", @"AXRow", @"AXCell"
        ]];
    });
    return roles;
}

// Enables Chromium/Electron web DOM exposure in macOS Accessibility.
static void DKSTEnableWebAX(AXUIElementRef app) {
    if (!app) return;
    AXUIElementSetAttributeValue(app, CFSTR("AXEnhancedUserInterface"), kCFBooleanTrue);
    AXUIElementSetAttributeValue(app, CFSTR("AXManualAccessibility"), kCFBooleanTrue);
}

// Extracts bounded interactive and readable UI elements from the frontmost
// application's focused window for hybrid AX+Vision grounding.
static NSArray *DKSTExtractAXElements(pid_t pid, CGRect displayBounds) {
    if (pid <= 0 || !AXIsProcessTrusted()) return @[];
    AXUIElementRef app = AXUIElementCreateApplication(pid);
    if (!app) return @[];
    DKSTEnableWebAX(app);

    AXUIElementRef rootWindow = NULL;
    CFTypeRef focusedWin = NULL;
    if (AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute, &focusedWin) == kAXErrorSuccess && focusedWin) {
        rootWindow = (AXUIElementRef)focusedWin;
    } else {
        CFTypeRef windowsRef = NULL;
        if (AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &windowsRef) == kAXErrorSuccess && windowsRef) {
            if (CFGetTypeID(windowsRef) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)windowsRef) > 0) {
                rootWindow = (AXUIElementRef)CFRetain(CFArrayGetValueAtIndex((CFArrayRef)windowsRef, 0));
            }
            CFRelease(windowsRef);
        }
    }
    CFRelease(app);
    if (!rootWindow) return @[];

    const NSUInteger maxElements = 80;
    const NSUInteger maxVisited = 600;
    const int maxDepth = 8;
    const CFTimeInterval deadline = CFAbsoluteTimeGetCurrent() + 0.15;

    NSSet<NSString *> *wantedRoles = DKSTInteractiveAXRoles();
    NSMutableArray *results = [NSMutableArray array];
    NSMutableArray *queue = [NSMutableArray arrayWithObject:@{ @"el": (__bridge id)rootWindow, @"depth": @0 }];
    CFRelease(rootWindow);

    NSUInteger visited = 0;
    NSUInteger idx = 0;
    while (idx < queue.count && results.count < maxElements && visited < maxVisited) {
        if (visited % 32 == 0 && CFAbsoluteTimeGetCurrent() > deadline) break;
        NSDictionary *node = queue[idx++];
        AXUIElementRef el = (__bridge AXUIElementRef)node[@"el"];
        int depth = [node[@"depth"] intValue];
        visited++;

        NSString *role = DKSTAXStringAttr(el, kAXRoleAttribute) ?: @"";
        if ([wantedRoles containsObject:role]) {
            CGRect frame;
            if (DKSTAXFrame(el, &frame) && CGRectIntersectsRect(displayBounds, frame)) {
                BOOL sensitive = [role isEqualToString:@"AXSecureTextField"];
                NSString *title = DKSTAXStringAttr(el, kAXTitleAttribute);
                NSString *desc = DKSTAXStringAttr(el, kAXDescriptionAttribute);
                NSString *placeholder = DKSTAXStringAttr(el, CFSTR("AXPlaceholderValue"));
                NSString *label = title.length > 0 ? title : (desc.length > 0 ? desc : (placeholder ?: @""));
                NSString *value = sensitive ? @"<redacted_password>" : DKSTAXStringAttr(el, kAXValueAttribute);
                label = DKSTTruncateString(label, 80);
                value = DKSTTruncateString(value, 120);

                // Skip empty static text or unlabelled container rows with no content.
                BOOL isStatic = [role isEqualToString:@"AXStaticText"];
                BOOL isRowOrCell = [role isEqualToString:@"AXRow"] || [role isEqualToString:@"AXCell"];
                if ((!isStatic && !isRowOrCell) || label.length > 0 || value.length > 0) {
                    BOOL enabled = DKSTAXBoolAttr(el, kAXEnabledAttribute, YES);
                    BOOL focused = DKSTAXBoolAttr(el, kAXFocusedAttribute, NO);
                    NSString *elID = [NSString stringWithFormat:@"e%lu", (unsigned long)(results.count + 1)];
                    NSMutableDictionary *entry = [NSMutableDictionary dictionaryWithDictionary:@{
                        @"id": elID,
                        @"role": role,
                        @"enabled": DKSTJSONBool(enabled),
                        @"desktop_x": @(frame.origin.x),
                        @"desktop_y": @(frame.origin.y),
                        @"desktop_w": @(frame.size.width),
                        @"desktop_h": @(frame.size.height)
                    }];
                    if (label.length > 0) entry[@"label"] = label;
                    if (value.length > 0) entry[@"value"] = value;
                    if (focused) entry[@"focused"] = @YES;
                    if (sensitive) entry[@"sensitive"] = @YES;
                    [results addObject:entry];
                }
            }
        }

        if (depth >= maxDepth) continue;
        CFTypeRef childrenRef = NULL;
        if (AXUIElementCopyAttributeValue(el, kAXChildrenAttribute, &childrenRef) == kAXErrorSuccess && childrenRef) {
            if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
                CFIndex count = CFArrayGetCount((CFArrayRef)childrenRef);
                CFIndex limit = MIN(count, 40);
                for (CFIndex i = 0; i < limit; i++) {
                    AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)childrenRef, i);
                    if (child) {
                        [queue addObject:@{ @"el": (__bridge id)child, @"depth": @(depth + 1) }];
                    }
                }
            }
            CFRelease(childrenRef);
        }
    }
    return results;
}

// Reads a deep, image-free Accessibility tree snapshot for fast text and UI
// inspection (including Chromium/Electron web content via AXManualAccessibility).
static NSDictionary *DKSTReadAXState(pid_t pid, NSString *appName, NSDictionary *args) {
    if (!AXIsProcessTrusted()) {
        return DKSTError(@"Accessibility permission is required. Enable the gateway app in System Settings > Privacy & Security > Accessibility.");
    }
    if (pid <= 0) return DKSTError(@"No target application PID available.");
    AXUIElementRef app = AXUIElementCreateApplication(pid);
    if (!app) return DKSTError(@"Could not access application accessibility object.");
    DKSTEnableWebAX(app);

    AXUIElementRef rootWindow = NULL;
    CFTypeRef focusedWin = NULL;
    if (AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute, &focusedWin) == kAXErrorSuccess && focusedWin) {
        rootWindow = (AXUIElementRef)focusedWin;
    } else {
        CFTypeRef windowsRef = NULL;
        if (AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &windowsRef) == kAXErrorSuccess && windowsRef) {
            if (CFGetTypeID(windowsRef) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)windowsRef) > 0) {
                rootWindow = (AXUIElementRef)CFRetain(CFArrayGetValueAtIndex((CFArrayRef)windowsRef, 0));
            }
            CFRelease(windowsRef);
        }
    }
    CFRelease(app);
    if (!rootWindow) return DKSTError(@"Target application has no accessible window.");

    NSString *windowTitle = DKSTAXStringAttr(rootWindow, kAXTitleAttribute) ?: @"";
    int maxDepth = [args[@"max_depth"] intValue];
    if (maxDepth <= 0) maxDepth = 14;
    if (maxDepth > 24) maxDepth = 24;
    int maxNodes = [args[@"max_nodes"] intValue];
    if (maxNodes <= 0) maxNodes = 150;
    if (maxNodes > 300) maxNodes = 300;
    NSString *query = [[args[@"query"] description] lowercaseString] ?: @"";
    query = [query stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];

    const NSUInteger maxVisited = 2000;
    const CFTimeInterval deadline = CFAbsoluteTimeGetCurrent() + 0.40;

    NSMutableArray *elements = [NSMutableArray array];
    NSMutableArray *textLines = [NSMutableArray array];
    NSMutableSet *seenText = [NSMutableSet set];
    NSMutableArray *queue = [NSMutableArray arrayWithObject:@{ @"el": (__bridge id)rootWindow, @"depth": @0 }];
    CFRelease(rootWindow);

    NSUInteger visited = 0;
    NSUInteger idx = 0;
    while (idx < queue.count && (int)elements.count < maxNodes && visited < maxVisited) {
        if (visited % 32 == 0 && CFAbsoluteTimeGetCurrent() > deadline) break;
        NSDictionary *node = queue[idx++];
        AXUIElementRef el = (__bridge AXUIElementRef)node[@"el"];
        int depth = [node[@"depth"] intValue];
        visited++;

        NSString *role = DKSTAXStringAttr(el, kAXRoleAttribute) ?: @"";
        BOOL sensitive = [role isEqualToString:@"AXSecureTextField"];
        NSString *title = DKSTAXStringAttr(el, kAXTitleAttribute);
        NSString *desc = DKSTAXStringAttr(el, kAXDescriptionAttribute);
        NSString *placeholder = DKSTAXStringAttr(el, CFSTR("AXPlaceholderValue"));
        NSString *label = title.length > 0 ? title : (desc.length > 0 ? desc : (placeholder ?: @""));
        NSString *value = sensitive ? @"<redacted_password>" : DKSTAXStringAttr(el, kAXValueAttribute);
        label = DKSTTruncateString(label, 140);
        value = DKSTTruncateString(value, 300);

        BOOL hasContent = label.length > 0 || value.length > 0;
        BOOL matchesQuery = query.length == 0 ||
            [[label lowercaseString] containsString:query] ||
            [[value lowercaseString] containsString:query] ||
            [[role lowercaseString] containsString:query];

        if (hasContent && matchesQuery) {
            NSString *line = value.length > 0 ? (label.length > 0 && ![label isEqualToString:value] ? [NSString stringWithFormat:@"%@: %@", label, value] : value) : label;
            if (line.length > 0 && ![seenText containsObject:line] && textLines.count < 200) {
                [seenText addObject:line];
                [textLines addObject:line];
            }
            BOOL enabled = DKSTAXBoolAttr(el, kAXEnabledAttribute, YES);
            BOOL focused = DKSTAXBoolAttr(el, kAXFocusedAttribute, NO);
            NSMutableDictionary *entry = [NSMutableDictionary dictionaryWithDictionary:@{
                @"role": role,
                @"depth": @(depth),
                @"enabled": DKSTJSONBool(enabled)
            }];
            if (label.length > 0) entry[@"label"] = label;
            if (value.length > 0) entry[@"value"] = value;
            if (focused) entry[@"focused"] = @YES;
            if (sensitive) entry[@"sensitive"] = @YES;
            CGRect frame;
            if (DKSTAXFrame(el, &frame)) {
                entry[@"desktop_x"] = @(frame.origin.x);
                entry[@"desktop_y"] = @(frame.origin.y);
                entry[@"desktop_w"] = @(frame.size.width);
                entry[@"desktop_h"] = @(frame.size.height);
            }
            [elements addObject:entry];
        }

        if (depth >= maxDepth) continue;
        CFTypeRef childrenRef = NULL;
        if (AXUIElementCopyAttributeValue(el, kAXChildrenAttribute, &childrenRef) == kAXErrorSuccess && childrenRef) {
            if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
                CFIndex count = CFArrayGetCount((CFArrayRef)childrenRef);
                CFIndex limit = MIN(count, 60);
                for (CFIndex i = 0; i < limit; i++) {
                    AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)childrenRef, i);
                    if (child) {
                        [queue addObject:@{ @"el": (__bridge id)child, @"depth": @(depth + 1) }];
                    }
                }
            }
            CFRelease(childrenRef);
        }
    }

    return @{
        @"application": appName ?: @"",
        @"pid": @(pid),
        @"window_title": windowTitle,
        @"visited_nodes": @(visited),
        @"element_count": @(elements.count),
        @"text_lines": textLines,
        @"elements": elements
    };
}

static NSDictionary *DKSTCaptureDisplay(CGDirectDisplayID display, NSString *path) {
    if (@available(macOS 14.0, *)) {
        NSBundle *framework = [NSBundle bundleWithPath:@"/System/Library/Frameworks/ScreenCaptureKit.framework"];
        if (![framework load]) return DKSTError(@"Could not load ScreenCaptureKit.");
        Class contentClass = NSClassFromString(@"SCShareableContent");
        Class filterClass = NSClassFromString(@"SCContentFilter");
        Class configClass = NSClassFromString(@"SCStreamConfiguration");
        Class managerClass = NSClassFromString(@"SCScreenshotManager");
        if (!contentClass || !filterClass || !configClass || !managerClass) return DKSTError(@"Display capture is unavailable.");
        dispatch_semaphore_t done = dispatch_semaphore_create(0);
        __block NSDictionary *result;
        [contentClass getShareableContentExcludingDesktopWindows:NO onScreenWindowsOnly:YES
            completionHandler:^(SCShareableContent *content, NSError *error) {
                SCDisplay *selected = nil;
                for (SCDisplay *candidate in content.displays) {
                    if (candidate.displayID == display) { selected = candidate; break; }
                }
                if (!selected) {
                    result = DKSTError(error.localizedDescription ?: @"The selected display is unavailable for capture.");
                    dispatch_semaphore_signal(done);
                    return;
                }
                SCContentFilter *filter = [[filterClass alloc] initWithDisplay:selected excludingWindows:@[]];
                SCStreamConfiguration *config = [[configClass alloc] init];
                CGDisplayModeRef mode = CGDisplayCopyDisplayMode(display);
                config.width = mode ? CGDisplayModeGetPixelWidth(mode) : selected.width;
                config.height = mode ? CGDisplayModeGetPixelHeight(mode) : selected.height;
                if (mode) CGDisplayModeRelease(mode);
                config.showsCursor = YES;
                [managerClass captureImageWithFilter:filter configuration:config completionHandler:^(CGImageRef image, NSError *captureError) {
                    NSData *png = image ? [[[NSBitmapImageRep alloc] initWithCGImage:image] representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
                    result = [png writeToFile:path atomically:YES] ? @{} : DKSTError(captureError.localizedDescription ?: @"Could not save the display capture.");
                    dispatch_semaphore_signal(done);
                }];
            }];
        if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 8 * NSEC_PER_SEC)) != 0) {
            return DKSTError(@"Display capture timed out.");
        }
        return result;
    }
    return display == CGMainDisplayID() ? @{ @"legacy_primary": @YES } : DKSTError(@"Secondary display capture requires macOS 14 or later.");
}

static BOOL DKSTPostKey(CGKeyCode code, CGEventFlags flags, BOOL down) {
    CGEventRef event = CGEventCreateKeyboardEvent(NULL, code, down);
    if (!event) return NO;
    CGEventSetFlags(event, flags); CGEventPost(kCGHIDEventTap, event); CFRelease(event);
    return YES;
}

static CGEventFlags DKSTParseModifiers(NSArray *modifiers) {
    CGEventFlags flags = 0;
    for (NSString *modifier in modifiers) {
        if ([modifier isEqualToString:@"command"]) flags |= kCGEventFlagMaskCommand;
        if ([modifier isEqualToString:@"control"]) flags |= kCGEventFlagMaskControl;
        if ([modifier isEqualToString:@"option"]) flags |= kCGEventFlagMaskAlternate;
        if ([modifier isEqualToString:@"shift"]) flags |= kCGEventFlagMaskShift;
    }
    return flags;
}

static BOOL DKSTReadPointer(CGPoint *outPoint) {
    CGEventRef pointer = CGEventCreate(NULL);
    if (!pointer) return NO;
    *outPoint = CGEventGetLocation(pointer);
    CFRelease(pointer);
    return YES;
}

static NSDictionary *DKSTWindowAction(pid_t pid, NSDictionary *args) {
    NSString *winAction = args[@"window_action"] ?: @"focus";
    NSString *titleFilter = [args[@"window_title"] lowercaseString];
    AXUIElementRef app = AXUIElementCreateApplication(pid);
    if (!app) return DKSTError(@"Could not access application accessibility object.");
    CFTypeRef windowsRef = NULL;
    if (AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &windowsRef) != kAXErrorSuccess || !windowsRef) {
        CFRelease(app);
        return DKSTError(@"Application has no accessible windows.");
    }
    AXUIElementRef target = NULL;
    if (CFGetTypeID(windowsRef) == CFArrayGetTypeID()) {
        CFIndex count = CFArrayGetCount((CFArrayRef)windowsRef);
        for (CFIndex i = 0; i < count; i++) {
            AXUIElementRef win = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)windowsRef, i);
            if (titleFilter.length == 0) {
                target = win;
                break;
            }
            NSString *t = [DKSTAXStringAttr(win, kAXTitleAttribute) lowercaseString] ?: @"";
            if ([t containsString:titleFilter]) {
                target = win;
                break;
            }
        }
    }
    if (!target) {
        CFRelease(windowsRef);
        CFRelease(app);
        return DKSTError(@"Matching window not found.");
    }
    if ([winAction isEqualToString:@"focus"] || [winAction isEqualToString:@"raise"]) {
        AXUIElementSetAttributeValue(target, kAXMinimizedAttribute, kCFBooleanFalse);
        AXUIElementPerformAction(target, kAXRaiseAction);
        AXUIElementSetAttributeValue(target, kAXMainAttribute, kCFBooleanTrue);
    } else if ([winAction isEqualToString:@"minimize"]) {
        AXUIElementSetAttributeValue(target, kAXMinimizedAttribute, kCFBooleanTrue);
    } else if ([winAction isEqualToString:@"maximize"]) {
        CFTypeRef zoomBtn = NULL;
        if (AXUIElementCopyAttributeValue(target, kAXZoomButtonAttribute, &zoomBtn) == kAXErrorSuccess && zoomBtn) {
            AXUIElementPerformAction((AXUIElementRef)zoomBtn, kAXPressAction);
            CFRelease(zoomBtn);
        } else {
            AXUIElementPerformAction(target, kAXRaiseAction);
        }
    } else if ([winAction isEqualToString:@"move"]) {
        CGPoint pt = CGPointMake([args[@"x"] doubleValue], [args[@"y"] doubleValue]);
        AXValueRef val = AXValueCreate(kAXValueCGPointType, &pt);
        if (val) { AXUIElementSetAttributeValue(target, kAXPositionAttribute, val); CFRelease(val); }
    } else if ([winAction isEqualToString:@"resize"]) {
        CGSize sz = CGSizeMake([args[@"width"] doubleValue], [args[@"height"] doubleValue]);
        AXValueRef val = AXValueCreate(kAXValueCGSizeType, &sz);
        if (val) { AXUIElementSetAttributeValue(target, kAXSizeAttribute, val); CFRelease(val); }
    } else {
        CFRelease(windowsRef);
        CFRelease(app);
        return DKSTError(@"Unsupported window_action.");
    }
    CFRelease(windowsRef);
    CFRelease(app);
    return @{ @"status": @"window_updated", @"window_action": winAction };
}

static NSDictionary *DKSTRun(NSString *action, NSDictionary *args) {
    NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
    NSRunningApplication *front = workspace.frontmostApplication;
    if ([action isEqualToString:@"resolve_app"]) {
        NSString *application = args[@"application"];
        NSURL *url = [workspace URLForApplicationWithBundleIdentifier:application];
        return @{ @"application": url.path ?: application };
    }
    if ([action isEqualToString:@"pointer_state"]) {
        CGPoint pt = CGPointZero;
        if (!DKSTReadPointer(&pt)) return DKSTError(@"Could not read pointer location.");
        BOOL escDown = CGEventSourceKeyState(kCGEventSourceStateHIDSystemState, 53);
        return @{ @"x": @(pt.x), @"y": @(pt.y), @"escape_down": DKSTJSONBool(escDown) };
    }
    if ([action isEqualToString:@"list_apps"]) {
        NSMutableArray *apps = [NSMutableArray array];
        for (NSRunningApplication *app in workspace.runningApplications) {
            if (app.activationPolicy != NSApplicationActivationPolicyRegular || app.terminated) continue;
            [apps addObject:@{ @"pid": @(app.processIdentifier), @"name": app.localizedName ?: @"",
                @"bundle_id": app.bundleIdentifier ?: @"", @"path": app.bundleURL.path ?: @"",
                @"frontmost": DKSTJSONBool(app.processIdentifier == front.processIdentifier) }];
        }
        return @{ @"applications": apps, @"host": @"gateway macOS desktop" };
    }
    if ([action isEqualToString:@"ax_state"]) {
        pid_t targetPID = [args[@"pid"] intValue];
        NSString *targetName = front.localizedName ?: @"";
        if (targetPID > 0) {
            NSRunningApplication *targetApp = [NSRunningApplication runningApplicationWithProcessIdentifier:targetPID];
            if (!targetApp || targetApp.terminated) {
                return DKSTError(@"No running application with this pid.");
            }
            targetName = targetApp.localizedName ?: @"";
        } else if (front) {
            targetPID = front.processIdentifier;
        }
        return DKSTReadAXState(targetPID, targetName, args);
    }
    if ([action isEqualToString:@"observe"]) {
        if (!CGPreflightScreenCaptureAccess()) return DKSTError(@"Screen Recording permission is required. Enable it for the gateway app in System Settings > Privacy & Security > Screen Recording, then restart the app.");
        CGDirectDisplayID display = [args[@"display_id"] unsignedIntValue] ?: CGMainDisplayID();
        uint32_t count = 0;
        if (CGGetActiveDisplayList(0, NULL, &count) != kCGErrorSuccess || count == 0) return DKSTError(@"No active displays.");
        NSMutableData *ids = [NSMutableData dataWithLength:count * sizeof(CGDirectDisplayID)];
        if (CGGetActiveDisplayList(count, ids.mutableBytes, &count) != kCGErrorSuccess) return DKSTError(@"Could not list displays.");
        const CGDirectDisplayID *active = ids.bytes;
        NSMutableArray *displays = [NSMutableArray arrayWithCapacity:count];
        NSDictionary *selected = nil;
        for (uint32_t i = 0; i < count; i++) {
            NSDictionary *geometry = DKSTDisplayGeometry(active[i]);
            [displays addObject:geometry];
            if (active[i] == display) selected = geometry;
        }
        if (!selected) return DKSTError(@"The requested display is inactive; observe an active display.");
        CGRect bounds = CGDisplayBounds(display);
        NSMutableArray *windows = [NSMutableArray array];
        NSArray *info = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        if (!info) return DKSTError(@"macOS did not return a window list.");
        for (NSDictionary *window in info) {
            if ([window[(id)kCGWindowLayer] intValue] != 0 || [window[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect windowBounds;
            NSDictionary *windowMetadata = window[(id)kCGWindowBounds];
            if (!windowMetadata || !CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)windowMetadata, &windowBounds) ||
                !CGRectIntersectsRect(bounds, windowBounds)) continue;
            [windows addObject:@{ @"owner": window[(id)kCGWindowOwnerName] ?: @"", @"title": window[(id)kCGWindowName] ?: @"",
                @"pid": window[(id)kCGWindowOwnerPID] ?: @0, @"bounds": window[(id)kCGWindowBounds] ?: @{} }];
        }
        Boolean axTrusted = AXIsProcessTrusted();
        NSMutableDictionary *metadata = [DKSTScreenMetadata(bounds, front.processIdentifier, front.localizedName, windows, axTrusted) mutableCopy];
        metadata[@"display"] = selected;
        metadata[@"displays"] = displays;
        if (axTrusted && front) {
            metadata[@"raw_elements"] = DKSTExtractAXElements(front.processIdentifier, bounds);
        }
        CGPoint ptr = CGPointZero;
        if (DKSTReadPointer(&ptr) && CGRectContainsPoint(bounds, ptr)) {
            metadata[@"cursor_desktop"] = @{ @"x": @(ptr.x), @"y": @(ptr.y) };
        }
        return metadata;
    }
    if ([action isEqualToString:@"switch_app"]) {
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:[args[@"pid"] intValue]];
        if (!app || app.terminated || app.activationPolicy != NSApplicationActivationPolicyRegular) return DKSTError(@"No switchable application with this pid. Call computer_list_apps again.");
        if (front.processIdentifier == app.processIdentifier) {
            return @{ @"status": @"already_frontmost", @"pid": @(app.processIdentifier) };
        }
        if (![app activateWithOptions:0]) {
            NSURL *bundle = app.bundleURL;
            if (!bundle.isFileURL || ![bundle.path.pathExtension.lowercaseString isEqualToString:@"app"]) {
                return DKSTError(@"Activation was rejected and the running app has no launchable bundle.");
            }
            return @{ @"status": @"activation_fallback", @"bundle_path": bundle.path };
        }
        return @{ @"status": @"activation_requested", @"pid": @(app.processIdentifier), @"next": @"Call computer_observe to verify focus before input." };
    }
    if (!AXIsProcessTrusted()) return DKSTError(@"Accessibility permission is required. Enable the gateway app in System Settings > Privacy & Security > Accessibility, then retry with a new observation.");
    if (!front || front.processIdentifier != [args[@"pid"] intValue]) return DKSTError(@"The foreground application changed. Call computer_observe before input.");
    NSDictionary *displayGeometry = args[@"display_geometry"];
    CGDirectDisplayID display = [displayGeometry[@"id"] unsignedIntValue];
    if (!display || !CGDisplayIsActive(display) || ![displayGeometry isEqualToDictionary:DKSTDisplayGeometry(display)]) {
        return DKSTError(@"The observed display changed. Call computer_observe again.");
    }
    CGRect displayBounds = CGDisplayBounds(display);

    if ([action isEqualToString:@"window"]) {
        return DKSTWindowAction(front.processIdentifier, args);
    } else if ([action isEqualToString:@"hover"]) {
        CGPoint point = CGPointMake([args[@"x"] doubleValue], [args[@"y"] doubleValue]);
        if (!CGRectContainsPoint(displayBounds, point)) return DKSTError(@"Hover is outside the observed display.");
        CGEventRef move = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, point, kCGMouseButtonLeft);
        if (!move) return DKSTError(@"Could not move the pointer.");
        CGEventSetFlags(move, 0); CGEventPost(kCGHIDEventTap, move); CFRelease(move);
    } else if ([action isEqualToString:@"click"]) {
        CGPoint point = CGPointMake([args[@"x"] doubleValue], [args[@"y"] doubleValue]);
        if (!CGRectContainsPoint(displayBounds, point)) return DKSTError(@"Click is outside the observed display.");
        CGEventFlags modFlags = DKSTParseModifiers(args[@"modifiers"]);
        CGEventRef move = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, point, kCGMouseButtonLeft);
        if (!move) return DKSTError(@"Could not move the pointer.");
        CGEventSetFlags(move, modFlags); CGEventPost(kCGHIDEventTap, move); CFRelease(move);
        usleep(30000);
        BOOL right = [args[@"button"] isEqualToString:@"right"];
        CGMouseButton button = right ? kCGMouseButtonRight : kCGMouseButtonLeft;
        NSInteger clicks = MAX(1, MIN(3, [args[@"clicks"] integerValue]));
        for (NSInteger n = 1; n <= clicks; n++) {
            CGEventRef down = CGEventCreateMouseEvent(NULL, right ? kCGEventRightMouseDown : kCGEventLeftMouseDown, point, button);
            CGEventRef up = CGEventCreateMouseEvent(NULL, right ? kCGEventRightMouseUp : kCGEventLeftMouseUp, point, button);
            if (!down || !up) { if (down) CFRelease(down); if (up) CFRelease(up); return DKSTError(@"Could not create mouse events."); }
            CGEventSetIntegerValueField(down, kCGMouseEventClickState, n);
            CGEventSetIntegerValueField(up, kCGMouseEventClickState, n);
            CGEventSetFlags(down, modFlags); CGEventSetFlags(up, modFlags);
            CGEventPost(kCGHIDEventTap, down);
            usleep(25000);
            CGEventPost(kCGHIDEventTap, up);
            CFRelease(down); CFRelease(up);
            if (n < clicks) usleep(35000);
        }
    } else if ([action isEqualToString:@"drag"]) {
        CGPoint from = CGPointMake([args[@"from_x"] doubleValue], [args[@"from_y"] doubleValue]);
        CGPoint to = CGPointMake([args[@"to_x"] doubleValue], [args[@"to_y"] doubleValue]);
        if (!CGRectContainsPoint(displayBounds, from) || !CGRectContainsPoint(displayBounds, to)) {
            return DKSTError(@"Drag endpoints are outside the observed display.");
        }
        CGEventRef move = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, from, kCGMouseButtonLeft);
        if (!move) return DKSTError(@"Could not start drag.");
        CGEventPost(kCGHIDEventTap, move); CFRelease(move);
        usleep(30000);
        CGEventRef down = CGEventCreateMouseEvent(NULL, kCGEventLeftMouseDown, from, kCGMouseButtonLeft);
        if (!down) return DKSTError(@"Could not create drag mouse-down event.");
        CGEventPost(kCGHIDEventTap, down); CFRelease(down);
        usleep(30000);
        const int steps = 10;
        for (int i = 1; i <= steps; i++) {
            double t = (double)i / (double)steps;
            CGPoint pt = CGPointMake(from.x + (to.x - from.x) * t, from.y + (to.y - from.y) * t);
            CGEventRef dragEv = CGEventCreateMouseEvent(NULL, kCGEventLeftMouseDragged, pt, kCGMouseButtonLeft);
            if (dragEv) { CGEventPost(kCGHIDEventTap, dragEv); CFRelease(dragEv); }
            usleep(15000);
        }
        CGEventRef up = CGEventCreateMouseEvent(NULL, kCGEventLeftMouseUp, to, kCGMouseButtonLeft);
        if (!up) return DKSTError(@"Could not create drag mouse-up event.");
        CGEventPost(kCGHIDEventTap, up); CFRelease(up);
    } else if ([action isEqualToString:@"type"]) {
        NSString *text = args[@"text"];
        BOOL clearFirst = [args[@"clear_first"] boolValue];
        BOOL submit = [args[@"submit"] boolValue];
        BOOL usePaste = [args[@"paste"] boolValue] || text.length > 50;
        if (clearFirst) {
            DKSTPostKey(0, kCGEventFlagMaskCommand, YES);
            DKSTPostKey(0, kCGEventFlagMaskCommand, NO);
            usleep(25000);
            DKSTPostKey(51, 0, YES);
            DKSTPostKey(51, 0, NO);
            usleep(25000);
        }
        if (usePaste) {
            NSPasteboard *pb = [NSPasteboard generalPasteboard];
            NSString *saved = [pb stringForType:NSPasteboardTypeString];
            [pb clearContents];
            [pb setString:text forType:NSPasteboardTypeString];
            usleep(20000);
            DKSTPostKey(9, kCGEventFlagMaskCommand, YES); // Cmd+V
            DKSTPostKey(9, kCGEventFlagMaskCommand, NO);
            usleep(140000);
            [pb clearContents];
            if (saved) [pb setString:saved forType:NSPasteboardTypeString];
        } else {
            // Unicode events preserve Korean and other non-ASCII text without touching the clipboard.
            for (NSUInteger i = 0; i < text.length;) {
                NSRange range = [text rangeOfComposedCharacterSequenceAtIndex:i];
                NSString *part = [text substringWithRange:range];
                if ([part isEqualToString:@"\n"] || [part isEqualToString:@"\r\n"]) {
                    DKSTPostKey(36, 0, YES); DKSTPostKey(36, 0, NO);
                    usleep(12000);
                    i = NSMaxRange(range);
                    continue;
                }
                if ([part isEqualToString:@"\t"]) {
                    DKSTPostKey(48, 0, YES); DKSTPostKey(48, 0, NO);
                    usleep(12000);
                    i = NSMaxRange(range);
                    continue;
                }
                UniChar *chars = calloc(part.length, sizeof(UniChar));
                if (!chars) return DKSTError(@"Could not allocate Unicode input.");
                [part getCharacters:chars range:NSMakeRange(0, part.length)];
                for (int down = 1; down >= 0; down--) {
                    CGEventRef event = CGEventCreateKeyboardEvent(NULL, 0, down);
                    if (!event) { free(chars); return DKSTError(@"Could not create Unicode keyboard event."); }
                    CGEventSetFlags(event, 0);
                    CGEventKeyboardSetUnicodeString(event, part.length, chars);
                    CGEventPost(kCGHIDEventTap, event); CFRelease(event);
                }
                free(chars);
                usleep(10000);
                i = NSMaxRange(range);
            }
        }
        if (submit) {
            usleep(30000);
            DKSTPostKey(36, 0, YES);
            DKSTPostKey(36, 0, NO);
        }
    } else if ([action isEqualToString:@"key"]) {
        CGEventFlags flags = DKSTParseModifiers(args[@"modifiers"]);
        CGKeyCode code = [args[@"key_code"] unsignedShortValue];
        BOOL down = DKSTPostKey(code, flags, YES);
        usleep(15000);
        BOOL up = DKSTPostKey(code, flags, NO);
        if (!down || !up) return DKSTError(@"Could not create keyboard events.");
    } else if ([action isEqualToString:@"scroll"]) {
        NSString *direction = args[@"direction"];
        int amount = [args[@"amount"] intValue];
        int vertical = [direction isEqualToString:@"up"] ? amount : ([direction isEqualToString:@"down"] ? -amount : 0);
        int horizontal = [direction isEqualToString:@"left"] ? amount : ([direction isEqualToString:@"right"] ? -amount : 0);
        CGPoint point = CGPointZero;
        if (args[@"x"] != nil && args[@"y"] != nil) {
            point = CGPointMake([args[@"x"] doubleValue], [args[@"y"] doubleValue]);
            if (!CGRectContainsPoint(displayBounds, point)) {
                return DKSTError(@"Scroll coordinates are outside the observed display.");
            }
            CGEventRef move = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, point, kCGMouseButtonLeft);
            if (move) { CGEventSetFlags(move, 0); CGEventPost(kCGHIDEventTap, move); CFRelease(move); }
            usleep(20000);
        } else {
            if (!DKSTReadPointer(&point)) {
                return DKSTError(@"Could not read the current mouse position.");
            }
            if (!CGRectContainsPoint(displayBounds, point)) {
                return DKSTError(@"Pointer is outside the observed display; pass x/y or element_id to scroll on this display.");
            }
        }
        CGEventRef event = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 2, vertical, horizontal);
        if (!event) return DKSTError(@"Could not create scroll event.");
        CGEventSetLocation(event, point);
        CGEventPost(kCGHIDEventTap, event); CFRelease(event);
    } else return DKSTError(@"Unknown native computer action.");
    return @{ @"status": @"input_posted", @"next": @"Call computer_observe and verify the actual result before continuing." };
}

char *DKSTComputerExecute(const char *action, const char *arguments) {
    @autoreleasepool {
        NSString *name = [NSString stringWithUTF8String:action];
        NSDictionary *args = [NSJSONSerialization JSONObjectWithData:[[NSString stringWithUTF8String:arguments] dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
        __block NSDictionary *result;
        void (^run)(void) = ^{ @try { result = DKSTRun(name, args); } @catch (NSException *e) { result = DKSTError(e.reason ?: @"Native desktop error"); } };
        if ([name isEqualToString:@"capture_display"]) {
            result = DKSTCaptureDisplay([args[@"display_id"] unsignedIntValue], args[@"application"]);
        } else if (NSThread.isMainThread) {
            run();
        } else {
            dispatch_sync(dispatch_get_main_queue(), run);
        }
        NSData *data = [NSJSONSerialization dataWithJSONObject:result options:0 error:nil];
        return strdup([[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding].UTF8String);
    }
}
