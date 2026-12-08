-keep class com.termux.terminal.** { *; }
-keep class com.termux.view.** { *; }

# Keep kotlinx.serialization generated serializers and @Serializable models.
-keepattributes *Annotation*, InnerClasses
-keep,includedescriptorclasses class app.jeex.terminal.core.model.** { *; }
-keep,includedescriptorclasses class app.jeex.terminal.core.net.**$$serializer { *; }
-keep,includedescriptorclasses class app.jeex.terminal.feature.ai.**$$serializer { *; }
-keepclassmembers class * {
    @kotlinx.serialization.Serializable <fields>;
}
-keepclassmembers class * {
    *** Companion;
}
-keepclasseswithmembers class * {
    public *** serializer(...);
}

# OkHttp / Tink optional platform classes.
-dontwarn org.bouncycastle.**
-dontwarn org.conscrypt.**
-dontwarn org.openjsse.**
-dontwarn javax.annotation.**
-dontwarn com.google.errorprone.annotations.**


