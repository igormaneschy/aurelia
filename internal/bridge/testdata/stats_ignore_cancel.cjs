const readline = require('node:readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });

const LATE_RESULT_DELAY_MS = 50;
let pendingStatsId = '';
let canceledStatsId = '';
let lateResultId = '';

rl.on('line', (line) => {
  let req;
  try {
    req = JSON.parse(line);
  } catch (err) {
    return;
  }
  const rid = req.request_id || '';
  const emit = (event, fields) => {
    process.stdout.write(JSON.stringify({ event, request_id: rid, ...fields }) + '\n');
  };
  switch (req.command) {
    case 'ping': {
      const state = [];
      if (pendingStatsId) state.push('stats-pending:' + pendingStatsId);
      if (canceledStatsId) state.push('stats-canceled:' + canceledStatsId);
      if (lateResultId) state.push('stats-late:' + lateResultId);
      emit('pong', { content: state.length > 0 ? state.join(' ') : 'idle' });
      break;
    }
    case 'get-session-stats':
      pendingStatsId = rid;
      emit('system', {});
      // Keep the request pending until the cancel path emits a late result.
      break;
    case 'cancel': {
      const target = req.target_request_id || '';
      if (target && target === pendingStatsId) {
        canceledStatsId = target;
        pendingStatsId = '';
        // Ignore the cancellation handshake: no cancel ack/result is emitted.
        // A late stats result arrives later and must be discarded by the proxy.
        setTimeout(() => {
          lateResultId = target;
          process.stdout.write(JSON.stringify({
            event: 'result',
            request_id: target,
            content: JSON.stringify({ session_id: 'late-stats', input_tokens: 999 }),
          }) + '\n');
        }, LATE_RESULT_DELAY_MS);
      }
      break;
    }
    default:
      emit('error', { message: 'unexpected command: ' + req.command });
      break;
  }
});

rl.on('close', () => process.exit(0));
