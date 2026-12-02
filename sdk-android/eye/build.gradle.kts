plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android { namespace = "ir.meetarash.eye"; compileSdk = 35
    defaultConfig { minSdk = 23; consumerProguardFiles("consumer-rules.pro") }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_1_8)
    }
}

dependencies {
    testImplementation(kotlin("test-junit"))
    testImplementation("org.json:json:20240303")
}
