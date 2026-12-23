#!/bin/bash

cd "$(dirname "$0")"

for f in webui*.png; do fb="$(echo $f | cut -d '.' -f1)" && cwebp -q 70 $fb.png -o $fb.webp; done
