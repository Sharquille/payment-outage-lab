#!/bin/sh
# Makes dist/payment-lab.zip, which people download from the website, and prints
# its fingerprint. Only files that are on GitHub go in, so no key can.
#   scripts/pack.sh [commit]
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
git archive --format=zip -9 --output=dist/payment-lab.zip "${1:-HEAD}" -- . \
	':(exclude)docs' ':(exclude)README.md' ':(exclude).github'
shasum -a 256 dist/payment-lab.zip
