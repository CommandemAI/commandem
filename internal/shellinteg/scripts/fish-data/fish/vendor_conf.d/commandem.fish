# Commandem fish integration (autoloaded from vendor_conf.d). Appends command
# marks to the tab's marks file and emits OSC 133 marks (DCS-wrapped inside
# screen). Opt out with COMMANDEM_SHELL_INTEGRATION=0 in your own config.fish.

# Restore XDG_DATA_DIRS for children: drop the entry this integration added.
if set -q COMMANDEM_TERM_XDG_ORIG
    if test -n "$COMMANDEM_TERM_XDG_ORIG"
        set -gx XDG_DATA_DIRS $COMMANDEM_TERM_XDG_ORIG
    else
        set -e XDG_DATA_DIRS
    end
    set -e COMMANDEM_TERM_XDG_ORIG
end

if set -q COMMANDEM_TERM_MARKS; and test -n "$COMMANDEM_TERM_MARKS"
    set -g __cm_marks $COMMANDEM_TERM_MARKS
    set -g __cm_nonce $COMMANDEM_TERM_NONCE
    set -e COMMANDEM_TERM_ID
    set -e COMMANDEM_TERM_MARKS
    set -e COMMANDEM_TERM_NONCE
    set -g __cm_running 0

    function __cm_now
        set -g __cm_ts (math (date +%s) '*' 1000)
    end

    function __cm_enc
        set -l s (string sub -l 2048 -- $argv[1])
        set s (string replace -a '%' '%25' -- $s)
        set s (string replace -a \t '%09' -- $s)
        set s (string replace -a \r '%0D' -- $s)
        set s (string replace -a \n '%0A' -- $s)
        # Every other byte below 0x20 (ESC included), as the design says.
        for i in (seq 1 31)
            switch $i
                case 9 10 13
                    continue
            end
            set -l ch (printf (printf '\\x%02x' $i))
            set s (string replace -a -- $ch (printf '%%%02X' $i) $s)
        end
        set -g __cm_encoded (string join '' -- $s)
    end

    function __cm_mark
        if set -q STY
            printf '\033P\033]133;%s;n=%s%s\007\033\\' $argv[1] $__cm_nonce "$argv[2]"
        else
            printf '\033]133;%s;n=%s%s\007' $argv[1] $__cm_nonce "$argv[2]"
        end
    end

    function __cm_on_preexec --on-event fish_preexec
        test "$COMMANDEM_SHELL_INTEGRATION" = 0; and return
        __cm_now
        __cm_enc $PWD
        set -l cwd $__cm_encoded
        # fish keeps no history line that starts with a space: log no text.
        if string match -q -r '^ ' -- "$argv[1]"
            set -g __cm_encoded '[not in history]'
        else
            __cm_enc "$argv[1]"
        end
        printf 'C\t%s\t%s\t%s\n' $__cm_ts $cwd $__cm_encoded >>$__cm_marks
        __cm_mark C
        set -g __cm_running 1
    end

    function __cm_on_postexec --on-event fish_postexec
        test "$COMMANDEM_SHELL_INTEGRATION" = 0; and return
        set -l rc $status
        __cm_now
        printf 'D\t%s\t%s\n' $__cm_ts $rc >>$__cm_marks
        __cm_mark D ";$rc"
        set -g __cm_running 0
    end

    function __cm_on_prompt --on-event fish_prompt
        test "$COMMANDEM_SHELL_INTEGRATION" = 0; and return
        __cm_now
        printf 'A\t%s\nB\t%s\n' $__cm_ts $__cm_ts >>$__cm_marks
        __cm_mark A
        __cm_mark B
    end
end
