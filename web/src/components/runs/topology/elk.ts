import Elk, { type ELK } from 'elkjs/lib/elk-api.js'
import ElkWorker from 'elkjs/lib/elk-worker.min.js?worker'

/** ELK in a worker of its own: a layout takes up to seconds and never holds the page. */
export const startElk = (): ELK => new Elk({ workerFactory: () => new ElkWorker() })
