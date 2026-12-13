#!/bin/bash
# Gera o APK (Kotlin) sem Android Studio. Requer kotlinc (KOTLIN_HOME). Requer ANDROID_HOME com build-tools 35 e platform android-34.
set -e
cd "$(dirname "$0")"
SDK=${ANDROID_HOME:-/opt/android}; BT=$SDK/build-tools/35.0.0; JAR=$SDK/platforms/android-34/android.jar
rm -rf out && mkdir -p out/classes out/assets
cp ../web/index.html ../web/fiscal.js ../web/sefaz.js ../web/nuvem.js ../web/nuvem-config.js ../web/icon.svg out/assets/ && cp -r ../web/fonts ../web/lib out/assets/ && mkdir -p out/assets/icp && cp icp/*.crt out/assets/icp/
$BT/aapt2 compile --dir res -o out/res.zip
$BT/aapt2 link -I $JAR --manifest AndroidManifest.xml -o out/base.apk out/res.zip -A out/assets --java out/gen
KT=${KOTLIN_HOME:-/opt/kotlinc}
javac --release 8 -classpath $JAR -d out/classes $(find out/gen -name '*.java')
$KT/bin/kotlinc -jvm-target 1.8 -cp $JAR:out/classes -d out/classes $(find src -name '*.kt') 2>&1 | grep -v -e warning -e Picked || true
(cd out/classes && jar cf ../app.jar .)
$BT/d8 --release --min-api 26 --lib $JAR --output out out/app.jar $KT/lib/kotlin-stdlib.jar
cd out && cp base.apk u.apk && zip -qj u.apk classes.dex && cd ..
$BT/zipalign -f 4 out/u.apk out/a.apk
[ -f chave.jks ] || keytool -genkeypair -keystore chave.jks -storepass natalia123 -keypass natalia123 -alias natalia -keyalg RSA -keysize 2048 -validity 10000 -dname "CN=Natalia Modas"
$BT/apksigner sign --ks chave.jks --ks-pass pass:natalia123 --out ../download/NataliaModas.apk out/a.apk
echo "APK: download/NataliaModas.apk"
