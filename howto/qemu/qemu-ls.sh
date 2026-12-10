#!/usr/bin/env bash
# List running QEMU VMs and QMP endpoints. bash 4.4+, run as root.
for f in /proc/[0-9]*/cmdline; do
  args=()
  { mapfile -d '' -t args < "$f"; } 2>/dev/null
  ((${#args[@]})) || continue
  case ${args[0]##*/} in qemu-system-*|qemu-kvm) ;; *) continue ;; esac
  pid=${f//[!0-9]/}

  name=- qmp=()
  unset chr; declare -A chr=()
  for ((i=1; i<${#args[@]}; i++)); do
    val=${args[i+1]-}
    case ${args[i]/#--/-} in
      -name) name=${val%%,*}; name=${name#guest=} ;;
      -qmp|-qmp-pretty) qmp+=("${val%%,*}") ;;
      -chardev)
        id= path= host= port=
        IFS=, read -ra kv <<<"$val"
        for p in "${kv[@]}"; do
          case $p in
            id=*) id=${p#*=} ;;     path=*) path=${p#*=} ;;
            host=*) host=${p#*=} ;; port=*) port=${p#*=} ;;
          esac
        done
        [[ $id ]] || continue
        if   [[ ${kv[0]} == socket && $path ]]; then chr[$id]=unix:$path
        elif [[ ${kv[0]} == socket && $port ]]; then chr[$id]=tcp:$host:$port
        else chr[$id]=${kv[0]}:$id; fi ;;
      -mon)
        [[ ,$val, == *,mode=control,* ]] || continue
        id=${val%%,*}
        [[ ,$val == *,chardev=* ]] && { id=${val##*chardev=}; id=${id%%,*}; }
        qmp+=("chardev:$id") ;;
    esac
  done

  ((${#qmp[@]})) || qmp=(none)
  for q in "${qmp[@]}"; do
    [[ $q == chardev:* ]] && q=${chr[${q#chardev:}]:-$q}
    printf '%s\t%s\t%s\n' "$pid" "$name" "$q"
  done
done
