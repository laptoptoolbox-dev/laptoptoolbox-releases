#!/usr/bin/env bash
# فحص قبل أي نشر: بناء ويندوز، vet، الاختبارات، وبعدين بناء الإصدار مع فحص العنوان.
set -euo pipefail
echo "— بناء ويندوز (cross-compile) —"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
echo "— vet —"
go vet ./...
echo "— الاختبارات —"
go test -count=1 .
echo "— بناء الإصدار —"
bash tools/build-release.sh "${1:-LaptopToolbox.exe}"
