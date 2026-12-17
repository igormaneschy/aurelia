const readline = require('node:readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });

const cancelCounts = new Map();
const deferredCancelResults = [];
const statsSeen = new Map();
let abortState = 'idle';

function emit(event) {
  process.stdout.write(JSON.stringify(event) + '\n');
}

rl.on('line', (line) => {
  let req;
  try {
    req = JSON.parse(line);
  } catch (err) {
    return;
  }
  const rid = req.request_id || '';
  const emitRid = (event, fields) => emit({ event, request_id: rid, ...fields });

  switch (req.command) {
    case 'ping': {
      const pending = deferredCancelResults.splice(0);
      for (const result of pending) emit(result);
      const counts = [...cancelCounts.entries()]
        .sort((a, b) => a[0].localeCompare(b[0]))
        .map(([target, count]) => target + '=' + count)
        .join(',');
      emitRid('pong', { content: 'cancels=' + (counts || 'none') + ' abort=' + abortState });
      break;
    }
    case 'query': {
      emitRid('system', {});
      // Keep the query pending until a test cancels it.
      break;
    }
    case 'get-session-stats': {
      const count = (statsSeen.get(rid) || 0) + 1;
      statsSeen.set(rid, count);
      if (count === 1) {
        emitRid('system', {});
      } else {
        emitRid('result', { content: JSON.stringify({ session_id: 'successor', input_tokens: 1 }) });
      }
      // First request stays pending; reuse of the same id returns its own result.
      break;
    }
    case 'cancel': {
      const target = req.target_request_id || '';
      cancelCounts.set(target, (cancelCounts.get(target) || 0) + 1);
      if (target.includes('late-stats')) {
        emit({
          event: 'result',
          request_id: target,
          content: JSON.stringify({ session_id: 'late-stats', input_tokens: 999 }),
        });
      }
      const result = { event: 'result', request_id: rid, content: 'canceled ' + target };
      if (target.startsWith('defer-ack-')) {
        deferredCancelResults.push(result);
      } else {
        emit(result);
      }
      break;
    }
    case 'abort': {
      abortState = 'processed';
      emitRid('result', { content: 'session aborted' });
      break;
    }
    default:
      emitRid('error', { message: 'unexpected command: ' + req.command });
      break;
  }
});

rl.on('close', () => process.exit(0));
