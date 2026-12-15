import { Controller, Get } from '@nestjs/common';
import { ProductService } from './product/product.service';

@Controller('categories')
export class CategoryController {
  constructor(private readonly productService: ProductService) {}

  @Get()
  list() {
    return this.productService.listCategories();
  }
}
