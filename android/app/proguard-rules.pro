-keep class mobile.** { *; }
-keep class go.** { *; }
-keep class dev.pxr0.fto.data.SafBridge { *; }
-keep class dev.pxr0.fto.data.SafBridge$* { *; }
-dontwarn go.**
-dontwarn mobile.**
-keep class * extends androidx.room.RoomDatabase {
    <init>();
}
