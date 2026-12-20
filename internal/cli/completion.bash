# Copyright 2026 Daniil Antoshin
# SPDX-License-Identifier: Apache-2.0

_tk_complete() {
    local last= cur=${COMP_WORDS[COMP_CWORD]} word prefix= i
    local -a words=()
    COMPREPLY=()
    # Bash normally treats '=' and ':' as word boundaries. Join flags and
    # qualified skill/model names, then return only the part being replaced.
    for ((i=1; i<COMP_CWORD; i++)); do
        word=${COMP_WORDS[i]}
        if [[ $word == = ]]; then
            if (( i+1 < COMP_CWORD )); then
                ((++i))
                words+=("${COMP_WORDS[i]}")
            fi
        elif [[ $word == : && ${#words[@]} -gt 0 ]]; then
            if (( i+1 == COMP_CWORD )); then
                prefix=${words[${#words[@]}-1]}:
                unset 'words[${#words[@]}-1]'
            else
                ((++i))
                words[${#words[@]}-1]+=:${COMP_WORDS[i]}
            fi
        else
            words+=("$word")
        fi
    done
    if [[ $cur == = ]]; then cur=; fi
    if (( ${#words[@]} )); then last=${words[${#words[@]}-1]}; fi
    case $last in
        --config|install)
            if [[ $last == --config || ( ${#words[@]} == 2 && ${words[0]} == @(plugins|skills) ) ]]; then
                while IFS= read -r word; do COMPREPLY+=("$word"); done < <(compgen -f -- "$cur")
                type compopt &>/dev/null && compopt -o filenames 2>/dev/null || :
                return 0
            fi ;;
    esac
    while IFS= read -r word; do
        COMPREPLY+=("${word#"$prefix"}")
    done < <(command "${COMP_WORDS[0]}" completion --words "${words[@]}" "$prefix$cur" 2>/dev/null)
}
complete -F _tk_complete tk
