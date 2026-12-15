import { Controller, Get, Query } from '@nestjs/common';
import { ProductService } from './product/product.service';

@Controller()
export class MarketplaceController {
  constructor(private readonly productService: ProductService) {}

  @Get('featured-products')
  getFeaturedProducts(@Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.productService.getFeaturedProducts(Number(limit), Number(offset));
  }
}
