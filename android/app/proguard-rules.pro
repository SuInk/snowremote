# Keep readable class/method names in stack traces and avoid reflection/serialization renaming surprises;
# R8 still performs full dead-code elimination (stripping unused Material Icons, unused SDK code, etc.).
-dontobfuscate
-keepattributes SourceFile,LineNumberTable

# gomobile JNI bridge & Kotlin implementations of mobilecore callback interfaces
-keep class go.** { *; }
-keep class mobilecore.** { *; }
-keep class * implements mobilecore.** { *; }
-keep class * implements go.Seq$GoObject { *; }
