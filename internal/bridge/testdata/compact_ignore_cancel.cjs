const readline = require('node:readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });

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
        case 'ping':
            emit('pong', {});
            break;
        case 'query':
            emit('assistant', { text: 'hello' });
            emit('result', { content: 'done' });
            break;
        case 'compact-session':
            // Stay pending: no compaction events and no terminal event.
            break;
        case 'cancel':
            // Deliberately ignore the cancellation handshake for compact-session.
            break;
        default:
            emit('error', { message: 'unknown command: ' + req.command });
            break;
    }
});

rl.on('close', () => process.exit(0));
