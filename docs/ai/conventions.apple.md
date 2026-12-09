# Conventions: the Apple apps

- **IMPORTANT: Follow the LATEST HIG**  
  Your memory of HIG is seriously outdated (pre-iOS 26), Refer to Apple HIG and reference CURRENT Apple application's 
  convention and implement it accordingly. You are constantly being stuck by macOS 10.15 Catalina design language
- **Duplicating platform-specific codes between the webUI in Swift is fine**:
  Most of the time, it clashes with SwiftUI's Scene models, so you are reinventing SwiftUI instead.
- **NO DUPLICATIONS ON BUSINESS ROUTINES**: But it doesn't when it comes to `libinaba` based business routines.  
  These should be platform agnostic, if it clashes with other platforms, notify user about the clash for resolution.
- **Do not reinvent the wheel.**: 
  people already solved most of the solution that you are writing 5000 lines of Swift. SEARCH UP FIRST.  
  Use system components if possible, DO NOT reimplement via springboard and UIKit by your own when we have
  proper equivalents provided by SwiftUI's design components.
- **Always keep feature-parity with webUI with caveats**
  The following can be removed from the app:
  - Authentication Settings (Passkeys, 2FA) since we handle that into OIDC and such, so it isn't viable here
- **PLATFORM FIRST, OUR BEHAVIOR SECOND**
  Do NOT rewire the system native behavior just to match with our standards,
  if that clashes, it requires redesign instead, notify user about the clash for resolution.
- **feature, realigned for platform**
  If there is specific design pattern on WebUI, but doesn't have exact match on Apple-side,
  try to use most adequate ones that how native handles.
- **Common Swift codes on `InabaKit`**
