#!/usr/bin/env bash
# بناء نسخة إصدار: بيرفض البناء لو عنوان المانيفست مش موجود، وبعد البناء
# بيتأكد إن العنوان موجود جوه الملف التنفيذي نفسه.
# الاستخدام: bash tools/build-release.sh [اسم الملف الناتج]
set -euo pipefail

DEFAULT_URL="https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/manifest.json"

# عنوان فاضي مقصود (المتغير متعرّف وقيمته فاضية) = بناء مرفوض.
# مفيش سقوط صامت على الافتراضي: ده اللي خلّى 1.3.9 و1.3.10 يخرجوا من غير عنوان.
if [ "${LTB_MANIFEST_URL+set}" = "set" ] && [ -z "${LTB_MANIFEST_URL// /}" ]; then
  echo "خطأ: عنوان المانيفست متعرّف وفاضي، والبناء مرفوض." >&2
  exit 1
fi

URL="${LTB_MANIFEST_URL:-$DEFAULT_URL}"
OUT="${1:-LaptopToolbox.exe}"

if [ -z "${URL// /}" ]; then
  echo "خطأ: مفيش عنوان مانيفست، والبناء مرفوض." >&2
  exit 1
fi
case "$URL" in
  https://*) ;;
  *) echo "خطأ: عنوان المانيفست لازم يبدأ بـ https:// — البناء مرفوض." >&2; exit 1 ;;
esac

# 1.4.68 (ملاحظة الـQA): البناء بأداة غير المثبتة في go.mod بيطلع ملف مختلف
# (GOTOOLCHAIN=go1.22.12 طلع 13,890,048 بايت ببصمة تانية). البناء بيتوقف.
PIN="$(awk '$1=="toolchain"{print $2}' go.mod)"
GOT="$(go env GOVERSION)"
if [ -n "$PIN" ] && [ "$GOT" != "$PIN" ]; then
  echo "خطأ: البناء شغّال بـ$GOT والـgo.mod مثبّت $PIN — البناء مرفوض." >&2
  exit 1
fi

export CGO_ENABLED=0
export GOOS=windows
export GOARCH=amd64

rm -f "$OUT"
go build -trimpath -buildvcs=false -ldflags "-s -w -H=windowsgui -X main.defaultUpdateManifest=$URL" -o "$OUT" .

N=$(grep -ao "$URL" "$OUT" | wc -l | tr -d ' ')
if [ "$N" = "0" ]; then
  echo "خطأ: العنوان مش موجود جوه الملف التنفيذي — البناء مرفوض ومش بيتسلّم." >&2
  rm -f "$OUT"
  exit 1
fi

# المانيفست اللي بيتنفّذ فعلًا هو اللي مدمج في الـexe من الـsyso، مش ملف
# app.manifest النصي. البوابة رفضت بناءً كان الملف النصي فيه requireAdministrator
# والـsyso لسه asInvoker — فالفحص هنا على الملف الناتج نفسه، ومقارن بالملف النصي.
WANT_LEVEL=$(grep -o 'requestedExecutionLevel level="[a-zA-Z]*"' app.manifest | sed 's/.*level="//; s/"//')
if [ -z "$WANT_LEVEL" ]; then
  echo "خطأ: مفيش requestedExecutionLevel في app.manifest — البناء مرفوض." >&2
  rm -f "$OUT"
  exit 1
fi
GOT_LEVEL=$(grep -ao 'requestedExecutionLevel level="[a-zA-Z]*"' "$OUT" | sed 's/.*level="//; s/"//' | head -1)
if [ "$GOT_LEVEL" != "$WANT_LEVEL" ]; then
  echo "خطأ: المانيفست المدمج «$GOT_LEVEL» مش زي app.manifest «$WANT_LEVEL» — البناء مرفوض." >&2
  rm -f "$OUT"
  exit 1
fi

echo "أداة البناء: $(go version)"
echo "بيئة البناء: CGO_ENABLED=$CGO_ENABLED GOOS=$GOOS GOARCH=$GOARCH"
echo "عنوان التحديث المدمج: $URL"
echo "عدد مرات ظهوره في الملف: $N"
echo "الحجم: $(stat -c%s "$OUT") بايت"
echo "sha256: $(sha256sum "$OUT" | cut -d' ' -f1)"
