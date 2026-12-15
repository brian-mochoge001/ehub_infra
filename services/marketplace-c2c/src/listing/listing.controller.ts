import { Body, Controller, Get, Param, Post, Query, Req, UseGuards } from '@nestjs/common';
import { Request } from 'express';
import { ListingService } from './listing.service';
import { JwtAuthGuard } from '../security/jwt-auth.guard';

type AuthenticatedRequest = Request & { user: { userId: string } };

@Controller(['listings', 'c2c/listings'])
export class ListingController {
  constructor(private readonly listingService: ListingService) {}

  @Get()
  list(@Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.listingService.listListings(Number(limit), Number(offset));
  }

  @Get('seller/:sellerId')
  getSellerListings(@Param('sellerId') sellerId: string, @Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.listingService.listListings(Number(limit), Number(offset), sellerId);
  }

  @Get(':id')
  getById(@Param('id') id: string) {
    return this.listingService.getListingById(id);
  }

  @Post()
  @UseGuards(JwtAuthGuard)
  create(@Req() request: AuthenticatedRequest, @Body() payload: Record<string, unknown>) {
    return this.listingService.createListing(request.user.userId, payload);
  }
}
