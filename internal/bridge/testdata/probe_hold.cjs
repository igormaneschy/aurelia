const readline = require('node:readline');
// Fake bridge for TestSchedulerRunsDueJobWhenProbeSlotIsBusy. The first ping is
// held, so its probe slot stays occupied, until a get-state command (a non-probe
// command the bridge accepts) answers it.
// Otherwise it behaves like cancel_bridge.cjs.
const rl = readline.createInterface({ input: process.stdin, terminal: false });
let active = '';
let canceled = '';
let heldRequestId = '';
let holdNextPing = true;

const send = (obj) => process.stdout.write(JSON.stringify(obj) + '\n');

rl.on('line', (line) => {
    const req = JSON.parse(line);
    const emit = (event, fields) => send({ event, request_id: req.request_id, ...fields });
    switch (req.command) {
        case 'query':
            active = req.request_id;
            if (req.prompt !== 'silent') emit('system', {});
            break;
        case 'cancel':
            if (active === req.target_request_id) {
                canceled = active;
                active = '';
            }
            break;
        case 'ping':
            if (holdNextPing) {
                holdNextPing = false;
                heldRequestId = req.request_id;
                break;
            }
            emit('pong', { content: active ? 'active:' + active : 'canceled:' + canceled });
            break;
        case 'get-state':
            if (heldRequestId) {
                send({ event: 'pong', request_id: heldRequestId, content: 'released' });
                heldRequestId = '';
            }
            emit('pong', { content: 'released' });
            break;
    }
});
