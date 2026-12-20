# Copyright 2026 Daniil Antoshin
# SPDX-License-Identifier: Apache-2.0

function __tk_complete
    set -l words (commandline -opc)
    set -l cur (commandline -ct)
    set -e words[1]
    set -l before
    for word in $words
        if string match -qr '^--[^=]+=' -- "$word"
            set -a before (string split -m 1 '=' -- "$word")
        else
            set -a before "$word"
        end
    end
    set -l last ""
    if test (count $before) -gt 0
        set last $before[-1]
    end
    if string match -qr '^--[^=]+=' -- "$cur"
        set -l pair (string split -m 1 '=' -- "$cur")
        if test "$pair[1]" = --config
            __fish_complete_path "$cur"
        else
            command tk completion --words $before "$pair[1]" "$pair[2]" 2>/dev/null | string replace -r '^' "$pair[1]="
        end
    else if test "$last" = --config; or begin; test (count $before) = 2; and contains -- "$before[1]" skills plugins; and test "$before[2]" = install; end
        __fish_complete_path "$cur"
    else
        command tk completion --words $before "$cur" 2>/dev/null
    end
end
complete -c tk -f -a '(__tk_complete)'
