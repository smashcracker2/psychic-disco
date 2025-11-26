from django.db import models
from django.contrib.auth.models import User
from files.models import File

class Transfer(models.Model):
    STATUS_CHOICES = [
        ('PENDING', 'Pending'),
        ('HASHING', 'Hashing'),
        ('SENDING', 'Sending'),
        ('SENT', 'Sent'),
        ('FAILED', 'Failed'),
    ]
    
    file = models.ForeignKey(File, on_delete=models.CASCADE)
    from_user = models.ForeignKey(User, on_delete=models.CASCADE, related_name='transfers_sent')
    to_username = models.CharField(max_length=150)
    status = models.CharField(max_length=10, choices=STATUS_CHOICES, default='PENDING')
    progress = models.IntegerField(default=0)
    transfer_speed_mbps = models.FloatField(default=0.0)
    eta_seconds = models.IntegerField(default=0)
    created_at = models.DateTimeField(auto_now_add=True)
    started_at = models.DateTimeField(null=True, blank=True)
    finished_at = models.DateTimeField(null=True, blank=True)
    error_message = models.TextField(blank=True, null=True)
    
    def __str__(self):
        return f"{self.file.original_name} -> {self.to_username} ({self.status})"
    
    class Meta:
        ordering = ['-created_at']
