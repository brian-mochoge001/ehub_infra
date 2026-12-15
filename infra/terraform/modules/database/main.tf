variable "vpc_id" {
  type = string
}

variable "private_subnet_ids" {
  type = list(string)
}

variable "environment" {
  type = string
}

variable "db_password" {
  type      = string
  sensitive = true
}

resource "aws_db_subnet_group" "db" {
  name        = "ehub-db-subnet-group-${var.environment}"
  subnet_ids  = var.private_subnet_ids
  description = "Database subnet group for eHub"
}

resource "aws_security_group" "db" {
  name        = "ehub-db-sg-${var.environment}"
  description = "Allow PostgreSQL access from private VPC subnets"
  vpc_id      = var.vpc_id

  ingress {
    from_port   = 5432
    to_port     = 5432
    protocol    = "tcp"
    cidr_blocks = ["10.0.0.0/16"]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = {
    Name = "ehub-db-sg-${var.environment}"
  }
}

resource "aws_db_instance" "postgres" {
  identifier             = "ehub-postgres-${var.environment}"
  engine                 = "postgres"
  engine_version         = "15.4"
  instance_class         = "db.t4g.medium"
  allocated_storage      = 50
  max_allocated_storage  = 500
  storage_type           = "gp3"
  db_name                = "ehub"
  username               = "postgres"
  password               = var.db_password
  db_subnet_group_name   = aws_db_subnet_group.db.name
  vpc_security_group_ids = [aws_security_group.db.id]
  skip_final_snapshot    = true
  publicly_accessible    = false

  tags = {
    Name = "ehub-postgres-${var.environment}"
  }
}
