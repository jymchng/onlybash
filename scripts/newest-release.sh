#!/usr/bin/env bash
# newest-release.sh DIR: downloads the newest released onlybash for this computer
# into DIR, which must not exist yet, checks it against checksums.txt, and prints
# its path. A release whose files are still on their way is passed over. Needs gh.
set -euo pipefail
dir=$1
repo=${GITHUB_REPOSITORY:-jymchng/onlybash}
case "$(uname -s)" in
	Linux) os=linux ext=tar.gz exe=onlybash ;;
	Darwin) os=darwin ext=tar.gz exe=onlybash ;;
	*) os=windows ext=zip exe=onlybash.exe ;;
esac
case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
mkdir "$dir"
for tag in $(gh release list -R "$repo" -L 5 --exclude-drafts --exclude-pre-releases --json tagName -q '.[].tagName'); do
	file="onlybash_${tag#v}_${os}_${arch}.$ext"
	gh release download "$tag" -R "$repo" -D "$dir/$tag" -p "$file" -p checksums.txt >&2 || continue
	[ -f "$dir/$tag/$file" ] && [ -f "$dir/$tag/checksums.txt" ] || continue
	(cd "$dir/$tag" && grep " $file\$" checksums.txt | sha256sum -c - >&2)
	if [ "$ext" = zip ]; then
		# Windows' own tar reads zip files; Git's shell has no unzip.
		"$(cygpath -u "$SYSTEMROOT")/System32/tar.exe" -xf "$dir/$tag/$file" -C "$dir/$tag" "$exe"
	else
		tar -xzf "$dir/$tag/$file" -C "$dir/$tag" "$exe"
	fi
	echo "$dir/$tag/$exe"
	exit 0
done
echo "no release of $repo has a file for $os/$arch" >&2
exit 1
