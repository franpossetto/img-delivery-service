export class ImgDeliveryError extends Error {
  readonly status: number;
  readonly code: string;
  readonly requestId?: string;

  constructor(status: number, code: string, message: string, requestId?: string) {
    super(message);
    this.name = 'ImgDeliveryError';
    this.status = status;
    this.code = code;
    this.requestId = requestId;
  }
}
