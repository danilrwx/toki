#compdef tk
# Copyright 2026 Daniil Antoshin
# SPDX-License-Identifier: Apache-2.0

_tk_zsh() {
    local arg cur=$PREFIX
    local -a before matches
    local i
    for ((i=2; i<CURRENT; i++)); do before+=("${words[i]}"); done
    if [[ $cur == --config=* ]]; then
        compset -P '--config='
        _files
        return
    elif [[ $cur == --*=* ]]; then
        before+=("${cur%%=*}")
        compset -P '*='
        cur=$PREFIX
    fi
    case ${before[-1]} in
        --config) _files; return ;;
        install) if (( ${#before} == 2 )) && [[ ${before[1]} == (skills|plugins) ]]; then _files; return; fi ;;
    esac
    while IFS= read -r arg; do matches+=("$arg"); done < <(command tk completion --words "${before[@]}" "$cur" 2>/dev/null)
    compadd -a matches
}

if [[ -n ${funcstack[1]} && ${funcstack[1]} == _tk ]]; then
    _tk_zsh "$@"
else
    compdef _tk_zsh tk
fi
