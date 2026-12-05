# The gomobile AAR is consumed as a local file, so its classes and JNI
# bindings must survive shrinking when a release build enables it.
-keep class mobile.** { *; }
-keep class go.** { *; }
