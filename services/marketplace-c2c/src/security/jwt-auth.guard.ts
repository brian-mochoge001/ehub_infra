import { CanActivate, ExecutionContext, Injectable, UnauthorizedException } from '@nestjs/common';
import { Request } from 'express';
import { bearerToken, verifySessionToken } from './session';

type AuthenticatedRequest = Request & { user?: { userId: string } };

@Injectable()
export class JwtAuthGuard implements CanActivate {
  canActivate(context: ExecutionContext): boolean {
    const request = context.switchToHttp().getRequest<AuthenticatedRequest>();
    const session = verifySessionToken(bearerToken(request.headers.authorization));
    if (!session) {
      throw new UnauthorizedException('A valid bearer token is required');
    }
    request.user = { userId: session.userId };
    return true;
  }
}
