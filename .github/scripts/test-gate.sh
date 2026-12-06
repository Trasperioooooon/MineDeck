#!/usr/bin/env bash
# 发版工作流（release.yml）用：查同一个提交上 Test 工作流（test.yml）的 Windows 任务是不是已经把整套 Go 测试跑过、并且过了。
# 过了就往 GITHUB_OUTPUT 写 tested=true，发版工作流不再跑一遍；别的情况一律写 tested=false，发版工作流照旧自己跑。
#
# 只有一种情况算「过了」：查到了这个提交（head_sha 和 GITHUB_SHA 一样）由推送触发的 Test 运行，里面叫 go 的那个任务
# 跑完了、结论是 success。查不到、还在跑等不到、没过、查的时候出错（没权限、网络、接口变了），都算没测过。
# 宁可多跑一遍，不能让没测过的提交发出去。
#
# 要的环境变量：GH_TOKEN、GITHUB_REPOSITORY、GITHUB_SHA、GITHUB_OUTPUT（工作流里都有）。
# 本机试：GITHUB_REPOSITORY=<owner/repo> GITHUB_SHA=<完整提交号> GITHUB_OUTPUT=<一个文件> bash .github/scripts/test-gate.sh
# GATE_APPEAR、GATE_MAX 是两个等待的秒数，本机试的时候可以改短。
set -u

appear_wait="${GATE_APPEAR:-180}" # Test 运行还没出现时最多等多久：标签常常紧跟着提交推上来，那时它可能还没建出来
max_wait="${GATE_MAX:-1200}"      # Test 还在跑时最多等多久

run_here() { # 没法认 Test 工作流的结果：在发版工作流里跑一遍
  echo "tested=false" >> "$GITHUB_OUTPUT"
  echo "$1。照旧在这里跑一遍测试。"
  exit 0
}

runs_api="repos/$GITHUB_REPOSITORY/actions/workflows/test.yml/runs?head_sha=$GITHUB_SHA&event=push&per_page=20"
start=$SECONDS
while :; do
  run=$(gh api "$runs_api" --jq "[.workflow_runs[] | select(.head_sha == \"$GITHUB_SHA\")] | sort_by(.run_number) | last | .id // empty") \
    || run_here "查 Test 工作流的运行时出错"
  if [ -z "$run" ]; then
    [ $((SECONDS - start)) -ge "$appear_wait" ] && run_here "这个提交上没有 Test 工作流的运行"
    sleep 15
    continue
  fi
  job=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/jobs?filter=latest&per_page=50" \
    --jq '[.jobs[] | select(.name == "go")] | last | if . == null then "" else "\(.status) \(.conclusion)" end') \
    || run_here "查 Test 工作流（运行 $run）的任务时出错"
  case "$job" in
    "completed success")
      echo "tested=true" >> "$GITHUB_OUTPUT"
      echo "Test 工作流（运行 $run）的 Windows 任务在这个提交上通过了，这里不再重跑。"
      exit 0
      ;;
    completed\ *) run_here "Test 工作流（运行 $run）的 Windows 任务没过（$job）" ;;
    "")
      # 运行刚建出来的时候里面的任务还没生成（标签紧跟着提交推上来时会碰上）：和「运行还没出现」一样先等一会儿，等不到再算找不到
      [ $((SECONDS - start)) -ge "$appear_wait" ] && run_here "Test 工作流（运行 $run）里找不到叫 go 的任务"
      sleep 15
      continue
      ;;
  esac
  [ $((SECONDS - start)) -ge "$max_wait" ] && run_here "等了 $max_wait 秒，Test 工作流（运行 $run）还没跑完（$job）"
  sleep 20
done
