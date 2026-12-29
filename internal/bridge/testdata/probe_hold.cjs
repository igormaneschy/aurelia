const readline = require('node:readline');
// Fake bridge for the busy-slot tests. The first ping is never answered, so it
// holds the probe slot until its caller's deadline ends. Each query completes
// with a result, and a later ping reports done:<request id>.
const rl = readline.createInterface({ input: process.stdin, terminal: false });
let finished = '';
let holdNextPing = true;

rl.on('line', (line) => {
    const req = JSON.parse(line);
    const emit = (event, fields) => {
        process.stdout.write(JSON.stringify({ event, request_id: req.request_id, ...fields }) + '\n');
    };
    switch (req.command) {
        case 'query':
            finished = req.request_id;
            emit('result', { content: 'done' });
            break;
        case 'ping':
            if (holdNextPing) {
                holdNextPing = false;
                break;
            }
            emit('pong', { content: finished ? 'done:' + finished : 'idle' });
            break;
    }
});
